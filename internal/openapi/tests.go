package openapi

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// TestFile is one file in the tests/ folder of a mock. It holds the cast and the tests.
// The cast says who and what exists in the world of the API, and the records and tests
// are written from it. liar test runs the tests, and liar import seeds them.
type TestFile struct {
	Cast  string `json:"cast,omitempty"`
	Tests []Test `json:"tests"`
}

// Test is one request, or several requests in order, sent to a mock whose store starts
// from data/.
type Test struct {
	Name string `json:"name"`
	// Assumed says what the test takes for granted and the spec does not say.
	Assumed string `json:"assumed,omitempty"`
	Steps   []Step `json:"steps"`
}

// Step is one request of a test, with the status that must answer it.
type Step struct {
	Method string `json:"method"`
	// Path is the request target as a client sends it, with the base path and the query.
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers,omitempty"`
	// Body is sent as JSON. If Headers sets another Content-Type and Body is a string, the
	// string is sent as it is.
	Body   json.RawMessage `json:"body,omitempty"`
	Status int             `json:"status"`
}

// The suffix of a file in tests/ names the kind of test that the file holds. A reader of
// the folder can then tell what liar import wrote from what an author wrote, and a
// re-import replaces only its own files. Two alternatives were rejected. One is a folder
// for each kind, which would split the tests of one resource over several folders. The
// other is an examples/ folder beside tests/, which would hold the same format as tests/.
// liar test reads every tests/*.json file whatever its suffix.
const (
	SeedSuffix    = ".seed.json"
	ExampleSuffix = ".example.json"
)

// seedTests returns the seed tests that liar import proposes for each route file, keyed
// by the tests/ path of the file. The tests are:
//   - For each operation whose request needs nothing invented, a test of its default answer.
//   - For a lookup, a test with the key of a seed record and a test with a key that no
//     record has.
//   - For a checked JSON body, a test with a body that its schema refuses.
//
// The paths of a nested resource take their parents from the same seed record. The tests
// are proposals. liar import runs them against the mock it wrote and keeps the ones that
// the mock answers as they say.
func (p *Plan) seedTests() map[string][]Test {
	return p.proposed(SeedSuffix, p.opSeedTests)
}

// exampleTests returns the example tests that liar import proposes for each route file,
// keyed by the tests/ path of the file. There is one test for each request example of the
// body of an operation. It must get the default answer of the operation. The tests are
// proposals, as seed tests are.
func (p *Plan) exampleTests() map[string][]Test {
	return p.proposed(ExampleSuffix, p.opExampleTests)
}

// proposed returns the tests that of builds for each operation. The result is keyed by
// the tests/ path of the route file, with suffix added.
func (p *Plan) proposed(suffix string, of func(o *operation, pattern string, values pathValues) []Test) map[string][]Test {
	out := map[string][]Test{}
	for _, rf := range p.routes {
		values := p.seedValues(rf)
		var tests []Test
		for _, pattern := range rf.paths {
			for _, o := range rf.ops[pattern] {
				tests = append(tests, of(o, pattern, values[pattern])...)
			}
		}
		if len(tests) > 0 {
			out["tests/"+rf.name+suffix] = tests
		}
	}
	return out
}

// pathValues holds the values that the parameters of a path take from a seed record,
// keyed by parameter. It also names which parameter is the key of the record. The test of
// a missing record replaces that value to get its 404.
type pathValues struct {
	of  map[string]string
	key string
}

// seedValues returns, for each pattern of rf whose parameters a seed record fills, the
// values that fill them. One value is the key of the first record of the model of a
// lookup. On the paths of a nested resource, each parent comes from the field of that
// record that holds it.
func (p *Plan) seedValues(rf *routeFile) map[string]pathValues {
	out := map[string]pathValues{}
	for _, pattern := range rf.paths {
		for _, o := range rf.ops[pattern] {
			if o.lookup == nil || o.lookup.model == nil {
				continue
			}
			v := p.lookupValues(o)
			if f := o.family; f != nil {
				out[f.collection] = pathValues{of: dropped(v.of, v.key)}
			}
			out[pattern] = v
		}
	}
	return out
}

// lookupValues returns the values that o, a lookup, takes from the first seed record of
// its model. These are its key and, on a nested resource, each parent.
func (p *Plan) lookupValues(o *operation) pathValues {
	rec := p.seedRecord(o.lookup.model)
	v := pathValues{of: map[string]string{}, key: o.lookup.param}
	if k := asPathValue(rec[o.lookup.field]); k != "" {
		v.of[o.lookup.param] = k
	}
	if o.family != nil {
		for _, pk := range o.family.parents {
			if pv := asPathValue(rec[pk.field]); pv != "" {
				v.of[pk.param] = pv
			}
		}
	}
	return v
}

func dropped(m map[string]string, key string) map[string]string {
	out := maps.Clone(m)
	delete(out, key)
	return out
}

// opSeedTests returns the seed tests proposed for o at pattern. The parameters of the
// pattern take their values from values.
func (p *Plan) opSeedTests(o *operation, pattern string, values pathValues) []Test {
	target, filled := fillParams(pattern, values.of)
	if !filled || o.requiresParams() {
		return nil
	}
	one := func(name string, st Step) Test { return Test{Name: o.method + " " + o.path + name, Steps: []Step{st}} }
	path := underBase(p.base, target)
	var out []Test
	if s := o.status(o.defaultKey); s > 0 && s < 400 && (o.body == nil || !o.body.required) && o.method != http.MethodDelete {
		out = append(out, one(" answers "+o.defaultKey, Step{Method: o.method, Path: path, Status: s}))
	}
	if values.key != "" && o.status("404") == 404 {
		gone := maps.Clone(values.of)
		gone[values.key] = "no-such-record"
		missing, _ := fillParams(pattern, gone)
		out = append(out, one(" of a record that is not there answers 404", Step{Method: o.method, Path: underBase(p.base, missing), Body: o.anyBody(), Status: 404}))
	}
	if o.body != nil && !o.body.nonJSON && o.status(o.body.invalid) > 0 {
		out = append(out, one(" with a body its schema refuses answers "+o.body.invalid,
			Step{Method: o.method, Path: path, Body: json.RawMessage(`"not what the schema describes"`), Status: o.status(o.body.invalid)}))
	}
	return out
}

// opExampleTests returns the example tests proposed for o at pattern. There is one test
// for each request example. It goes to the same path as a seed test. It expects the
// default answer of o if that answer is a 2xx. An operation that needs a query or header
// parameter gets no test, as for a seed test.
func (p *Plan) opExampleTests(o *operation, pattern string, values pathValues) []Test {
	if o.body == nil || len(o.body.examples) == 0 {
		return nil
	}
	target, filled := fillParams(pattern, values.of)
	status := o.status(o.defaultKey)
	if !filled || o.requiresParams() || status < 200 || status > 299 {
		return nil
	}
	var out []Test
	for _, ex := range o.body.examples {
		body, err := json.Marshal(ex.value)
		if err != nil {
			continue
		}
		name := " with its example"
		if ex.name != "" {
			name = " with the example " + ex.name
		}
		out = append(out, Test{
			Name:  o.method + " " + o.path + name + " answers " + o.defaultKey,
			Steps: []Step{{Method: o.method, Path: underBase(p.base, target), Body: body, Status: status}},
		})
	}
	return out
}

// requiresParams reports whether a request to o needs a query or header parameter that
// the seed has no value for.
func (o *operation) requiresParams() bool {
	return slices.ContainsFunc(o.params, func(c paramCheck) bool { return c.required && c.in != "path" })
}

// status returns the status with which o answers key. It returns 0 if o declares no such
// response.
func (o *operation) status(key string) int {
	for _, r := range o.responses {
		if r.key == key {
			return r.status
		}
	}
	return 0
}

// anyBody returns a body that a write accepts far enough to reach its lookup. It is an
// empty object if o checks a JSON body. The body does not matter, because a write to a
// missing record answers 404 before the body counts.
func (o *operation) anyBody() json.RawMessage {
	if o.body == nil || o.body.nonJSON {
		return nil
	}
	return json.RawMessage(`{}`)
}

// seedRecord returns the first seed record of m, or nil if there is none.
func (p *Plan) seedRecord(m *model) map[string]any {
	for _, d := range p.data {
		if d.model == m && len(d.records) > 0 {
			rec, _ := d.records[0].(map[string]any)
			return rec
		}
	}
	return nil
}

// asPathValue returns v as the text that a path segment holds. It returns "" for a value
// that no segment can hold.
func asPathValue(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64, int, int64, bool:
		b, _ := json.Marshal(v)
		return string(b)
	}
	return ""
}

// fillParams returns pattern with each parameter replaced by its value. The bool is false
// if a parameter has no value.
func fillParams(pattern string, values map[string]string) (string, bool) {
	segs := strings.Split(pattern, "/")
	for i, s := range segs {
		if name, ok := strings.CutPrefix(s, "{"); ok {
			v := values[strings.TrimSuffix(name, "}")]
			if v == "" {
				return "", false
			}
			segs[i] = url.PathEscape(v)
		}
	}
	return strings.Join(segs, "/"), true
}

// underBase returns path below base, as a client sends it.
func underBase(base, path string) string {
	switch {
	case base == "":
		return path
	case path == "/":
		return base
	}
	return base + path
}
