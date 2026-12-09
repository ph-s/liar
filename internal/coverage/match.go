package coverage

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/ph-s/liar/internal/openapi"
	"github.com/ph-s/liar/internal/validate"
)

// evidence holds everything that can show an element: the steps of the passing tests, the
// requests that the mock sent, the records in data/, and the text of the routes.
type evidence struct {
	base     string
	runs     []run
	sent     map[uint64][]Sent   // keyed by the ID of the request whose answer they followed
	records  map[string][]any    // keyed by data/ file
	routes   string              // the text of routes/ and lib/, where a webhook's function is called
	declared map[string][]string // keyed by operation, the response codes it declares
	problems []string
	// compiled holds each schema document, compiled once. The response schemas of a large spec
	// bundle hundreds of schema files, and many elements share one document.
	compiled map[uintptr]*validate.Schema
}

func newEvidence(dir string, elements []openapi.Element, base string, runs []run, sends []Sent) *evidence {
	ev := &evidence{base: base, sent: map[uint64][]Sent{}, declared: map[string][]string{}, routes: routeText(dir), compiled: map[uintptr]*validate.Schema{}}
	for _, r := range runs {
		if r.passed() {
			ev.runs = append(ev.runs, r)
		}
	}
	for _, s := range sends {
		ev.sent[s.After] = append(ev.sent[s.After], s)
	}
	for _, el := range elements {
		if el.Kind == openapi.KindResponse {
			code, _, _ := strings.Cut(el.Name, " ")
			ev.declared[el.Op] = append(ev.declared[el.Op], code)
		}
	}
	ev.records, ev.problems = readRecords(dir, elements)
	return ev
}

// shownBy returns what shows el: the name of a passing test, a data/ file, or "" if nothing
// does.
func (ev *evidence) shownBy(el openapi.Element) string {
	switch el.Kind {
	case openapi.KindVariation, openapi.KindRelation:
		return ev.recordShowing(el)
	case openapi.KindWebhook:
		if el.Field == "" || !strings.Contains(ev.routes, "."+el.Field+"(") {
			return ""
		}
		return ev.testWhere(func(_ run, st stepRun) bool { return ev.sends(st, el.Sends) })
	case openapi.KindLink:
		return ev.linkShowing(el)
	}
	return ev.testWhere(func(_ run, st stepRun) bool {
		return ev.routedTo(st, el.Method, el.Pattern) && ev.stepShows(el, st)
	})
}

// testWhere returns the name of the first passing test that has a step for which shows is
// true, or "" if there is none.
func (ev *evidence) testWhere(shows func(run, stepRun) bool) string {
	for _, r := range ev.runs {
		for _, st := range r.steps {
			if shows(r, st) {
				return r.name
			}
		}
	}
	return ""
}

// recordShowing returns what shows el, a variation or a relation. That is the data/ file with a
// record that shows el. If there is none, it is the test with a body that shows el. If there
// is none either, it returns "".
func (ev *evidence) recordShowing(el openapi.Element) string {
	if slices.ContainsFunc(ev.records[el.File], func(rec any) bool { return ev.recordShows(el, rec) }) {
		return el.File
	}
	return ev.testWhere(func(_ run, st stepRun) bool { return ev.bodyShows(el, st.body) })
}

// linkShowing returns the name of the passing test that shows el, a link, or "" if there is
// none. The test needs a step that the link's operation answered with the link's status. A
// later step must go to the operation that the link names.
func (ev *evidence) linkShowing(el openapi.Element) string {
	for _, r := range ev.runs {
		from := slices.IndexFunc(r.steps, func(st stepRun) bool {
			return ev.routedTo(st, el.Method, el.Pattern) && st.answer.Status == el.Status
		})
		if from >= 0 && slices.ContainsFunc(r.steps[from+1:], func(st stepRun) bool { return opNamed(st, el.Target) }) {
			return r.name
		}
	}
	return ""
}

// routedTo reports whether the router sent st to method and pattern. The pattern is the
// spec's, so it is placed under the base first.
func (ev *evidence) routedTo(st stepRun, method, pattern string) bool {
	return st.answer.Method == method && st.answer.Pattern == underBase(pattern, ev.base)
}

// sends reports whether the answer to st made the mock send a request with method.
func (ev *evidence) sends(st stepRun, method string) bool {
	return slices.ContainsFunc(ev.sent[st.answer.ID], func(s Sent) bool { return s.Method == method })
}

// stepShows reports whether a passing step that was routed to el's operation shows el.
func (ev *evidence) stepShows(el openapi.Element, st stepRun) bool {
	switch el.Kind {
	case openapi.KindOperation:
		return true
	case openapi.KindResponse:
		return (!st.prefer || el.Preferable) && statusMatches(el, st.answer.Status, ev.declared[el.Op]) && ev.bodyFits(el, st.answer)
	case openapi.KindBody:
		return len(st.body) > 0 && mediaOf(st.sent.Header.Get("Content-Type")) == mediaOf(el.MediaType)
	case openapi.KindParameter:
		return paramSent(el, st)
	case openapi.KindSecurity:
		return st.answer.Status == http.StatusUnauthorized || st.answer.Status == http.StatusForbidden
	case openapi.KindList:
		return st.answer.Status < 400 && slices.ContainsFunc(el.Params, st.query.Has) && listShows(el, st)
	case openapi.KindCallback:
		return ev.sends(st, el.Sends)
	}
	return false
}

// bodyFits reports whether ans has the media type that el, a response, declares, and a body
// that its schema accepts. A body that was cut short is not checked against the schema.
func (ev *evidence) bodyFits(el openapi.Element, ans Answer) bool {
	if el.MediaType != "" && mediaOf(ans.Header.Get("Content-Type")) != mediaOf(el.MediaType) {
		return false
	}
	if el.Schema == nil || ans.Body == "" || ans.Cut {
		return true
	}
	var v any
	if json.Unmarshal([]byte(ans.Body), &v) != nil {
		return false
	}
	return ev.accepts(el, v)
}

// accepts reports whether v conforms to el's schema. A schema that does not compile accepts
// nothing.
func (ev *evidence) accepts(el openapi.Element, v any) bool {
	key := reflect.ValueOf(el.Schema).Pointer()
	sch, ok := ev.compiled[key]
	if !ok {
		sch, _ = validate.CompileValue(el.Schema)
		ev.compiled[key] = sch
	}
	return sch != nil && sch.Accepts(v)
}

// paramSent reports whether st sent el, a parameter. Every request routed to an operation
// carries that operation's path parameters.
func paramSent(el openapi.Element, st stepRun) bool {
	switch el.In {
	case "path":
		return true
	case "querystring":
		return len(st.query) > 0
	case "query":
		return st.query.Has(el.Field)
	case "header":
		return st.sent.Header.Get(el.Field) != ""
	case "cookie":
		_, err := st.sent.Cookie(el.Field)
		return err == nil
	}
	return false
}

// statusMatches reports whether status is the status that el, a response, declares. It matches
// the declared code. It also matches the declared range, such as 2XX, if the operation
// declares no code for status. It matches default if the operation declares neither.
// siblings are the codes that the operation declares.
func statusMatches(el openapi.Element, status int, siblings []string) bool {
	code, _, _ := strings.Cut(el.Name, " ")
	exact := strconv.Itoa(status)
	ranged := exact[:1] + "XX"
	has := func(c string) bool {
		return slices.ContainsFunc(siblings, func(s string) bool { return strings.EqualFold(s, c) })
	}
	switch {
	case code == exact:
		return true
	case strings.EqualFold(code, ranged):
		return !has(exact)
	case code == "default":
		return !has(exact) && !has(ranged)
	}
	return false
}

// underBase returns pattern as the router names it when the mock is served under base.
func underBase(pattern, base string) string {
	switch {
	case base == "":
		return pattern
	case pattern == "/":
		return base
	}
	return base + pattern
}

// opNamed reports whether st was a request to op. op is named as an element's Op is, for
// example "GET /pets/{petId}". The method must be the same. The pattern must have the same
// segments, whatever its parameters are named.
func opNamed(st stepRun, op string) bool {
	method, path, _ := strings.Cut(op, " ")
	return st.answer.Method == method && sameShape(st.answer.Pattern, path)
}

// sameShape reports whether a router pattern ends with path, a spec path. A parameter matches
// a parameter, whatever its name.
func sameShape(pattern, path string) bool {
	ps, ss := strings.Split(pattern, "/"), strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(ps) < len(ss) {
		return false
	}
	ps = ps[len(ps)-len(ss):]
	for i := range ss {
		param := strings.HasPrefix(ss[i], "{")
		if param != strings.HasPrefix(ps[i], "{") || !param && ps[i] != ss[i] {
			return false
		}
	}
	return true
}
