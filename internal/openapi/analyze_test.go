package openapi

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func analyzeFixture(t *testing.T, name string) (*Plan, []Warning) {
	t.Helper()
	p, warnings, err := analyze(parseFixture(t, name), Options{})
	if err != nil {
		t.Fatalf("analyze %s: %v", name, err)
	}
	return p, warnings
}

// findOp returns the operation that p serves at method and pattern, and the route file that
// holds it.
func findOp(t *testing.T, p *Plan, method, pattern string) (*routeFile, *operation) {
	t.Helper()
	for _, rf := range p.routes {
		for _, o := range rf.ops[pattern] {
			if o.method == method {
				return rf, o
			}
		}
	}
	t.Fatalf("no %s %s in the plan", method, pattern)
	return nil, nil
}

func modelNamed(t *testing.T, p *Plan, name string) *model {
	t.Helper()
	for _, m := range p.models {
		if m.name == name {
			return m
		}
	}
	t.Fatalf("no model %s in the plan", name)
	return nil
}

// TestPlanAnswersFromRecords checks two kinds of GET. A GET that answers a model by a path
// parameter finds the record whose field the parameter names. A GET that answers a list of the
// model filters it by the query parameters that are named like a field.
func TestPlanAnswersFromRecords(t *testing.T) {
	t.Parallel()
	p, _ := analyzeFixture(t, filepath.Join("petstore3", "openapi.yaml"))
	tests := []struct {
		pattern           string
		model, field, prm string
		wantList          bool
		wantFilters       []listFilter
	}{
		{pattern: "/pet/{petId}", model: "Pet", field: "id", prm: "petId"},
		{pattern: "/store/order/{orderId}", model: "Order", field: "id", prm: "orderId"},
		{pattern: "/user/{username}", model: "User", field: "username", prm: "username"},
		{pattern: "/pet/findByStatus", model: "Pet", wantList: true, wantFilters: []listFilter{{name: "status"}}},
		{pattern: "/pet/findByTags", model: "Pet", wantList: true, wantFilters: []listFilter{{name: "tags", array: true, explode: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			rf, o := findOp(t, p, "GET", tt.pattern)
			// Pet is a stateful resource, so its records come from the store and not from a local.
			binds := slices.ContainsFunc(rf.records, func(m *model) bool { return m.name == tt.model })
			if stored := o.stored != nil && o.stored.model.name == tt.model; binds == stored {
				t.Errorf("routes/%s.jsonnet binds %s's records %v, and reads them from the store %v: want one", rf.name, tt.model, binds, stored)
			}
			def := o.responses[slices.IndexFunc(o.responses, func(r response) bool { return r.key == o.defaultKey })]
			if tt.wantList {
				rv, ok := def.body.(recordsValue)
				if !ok || rv.model.name != tt.model || !slices.Equal(rv.filters, tt.wantFilters) {
					t.Errorf("default response = %#v, want %s's records filtered by %v", def.body, tt.model, tt.wantFilters)
				}
				if o.lookup != nil {
					t.Errorf("a list has a lookup: %+v", o.lookup)
				}
				return
			}
			if o.lookup == nil || o.lookup.model.name != tt.model || o.lookup.field != tt.field || o.lookup.param != tt.prm {
				t.Fatalf("lookup = %+v, want %s by %s from {%s}", o.lookup, tt.model, tt.field, tt.prm)
			}
			if def.body != (codeValue{"found"}) {
				t.Errorf("default response = %#v, want the record found", def.body)
			}
		})
	}
	keys := map[string][]string{}
	for _, d := range p.data {
		keys[d.model.name] = d.keys
	}
	want := map[string][]string{"Order": {"id"}, "Pet": {"id"}, "User": {"username"}}
	if !maps.EqualFunc(keys, want, slices.Equal) {
		t.Errorf("data/ keys = %v, want %v", keys, want)
	}
}

// TestPlanAllocatesABodyStemOnce checks that analysis claims the stem of the file of an inline
// body schema once. If a model already holds the stem, the claim moves to the next one.
// Writing the files claims nothing more.
func TestPlanAllocatesABodyStemOnce(t *testing.T) {
	t.Parallel()
	p, _ := analyzeFixture(t, filepath.Join("plan", "body-stem.yaml"))
	_, add := findOp(t, p, "POST", "/things")
	_, put := findOp(t, p, "PUT", "/things")
	if add.body == nil || add.body.stem != "addThingBody2" {
		t.Errorf("POST /things body = %+v, want the stem addThingBody2", add.body)
	}
	if put.body == nil || put.body.stem != "addThingBody" {
		t.Errorf("PUT /things body = %+v, want the model's stem addThingBody", put.body)
	}
	if got := slices.Sorted(maps.Keys(p.schemas)); !slices.Equal(got, []string{"addThingBody", "addThingBody2"}) {
		t.Errorf("schema/ files = %v, want one per model and one for the inline body", got)
	}

	again, _ := analyzeFixture(t, filepath.Join("plan", "body-stem.yaml"))
	first, err := emit(p, Options{Source: "body-stem.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := emit(p, Options{Source: "body-stem.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(first, second) {
		t.Error("emitting one plan twice wrote different files")
	}
	if !reflect.DeepEqual(p, again) {
		t.Error("emit changed the plan it was handed")
	}
}

// TestPlanBindsOnlyWhatItUses checks that a file binds a model or a rand native only if one of
// its values uses it. It uses derive only where a field draws from a seed of its own. It uses
// nothing for a value that the spec gives.
func TestPlanBindsOnlyWhatItUses(t *testing.T) {
	t.Parallel()
	p, _ := analyzeFixture(t, filepath.Join("plan", "uses.yaml"))
	tests := []struct {
		name       string
		uses       uses
		wantModels []string
		wantRand   bool
	}{
		{name: "a model whose every field is given", uses: modelNamed(t, p, "Fixed").uses},
		{name: "a model with a drawn field", uses: modelNamed(t, p, "Drawn").uses, wantRand: true},
		{name: "a model that holds another", uses: modelNamed(t, p, "Wraps").uses, wantModels: []string{"Fixed"}, wantRand: true},
		{name: "a model that is an enum", uses: modelNamed(t, p, "Picks").uses, wantRand: true},
		{name: "a route answering a given example and a model's value", uses: routeNamed(t, p, "fixed").uses, wantModels: []string{"Drawn", "Fixed"}},
		{name: "a route drawing from its own seed", uses: routeNamed(t, p, "number").uses, wantRand: true},
		{name: "a route with no content", uses: routeNamed(t, p, "bad").uses},
	}
	files, err := emit(p, Options{Source: "uses.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := slices.Sorted(maps.Keys(tt.uses.models)); !slices.Equal(got, tt.wantModels) {
				t.Errorf("models = %v, want %v", got, tt.wantModels)
			}
			if got := *tt.uses.rand; got != tt.wantRand {
				t.Errorf("draws with rand = %v, want %v", got, tt.wantRand)
			}
		})
	}
	for _, path := range []string{"model/Fixed.libsonnet", "routes/fixed.jsonnet", "routes/bad.jsonnet"} {
		if strings.Contains(files[path], "liar/rand.libsonnet") {
			t.Errorf("%s draws nothing but imports liar/rand.libsonnet:\n%s", path, files[path])
		}
	}
}

func routeNamed(t *testing.T, p *Plan, name string) *routeFile {
	t.Helper()
	for _, rf := range p.routes {
		if rf.name == name {
			return rf
		}
	}
	t.Fatalf("no route file %s in the plan", name)
	return nil
}

// TestWarningsLocateThemselves checks that a warning names its place in the spec, as a
// pointer and the line that the pointer is on. The warning prints as it always has.
func TestWarningsLocateThemselves(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fixture string
		want    []Warning
		text    []string
	}{
		{
			fixture: filepath.Join("features30", "openapi.yaml"),
			want: []Warning{{
				Pointer: "#/paths/~1shelves~1{name}.json", Line: 83, Op: "path /shelves/{name}.json", Skipped: true,
				Msg: `segment "{name}.json" mixes a parameter with text, and liar's router matches a parameter only as a whole segment`,
			}},
			text: []string{`skipped path /shelves/{name}.json: segment "{name}.json" mixes a parameter with text, and liar's router matches a parameter only as a whole segment`},
		},
		{
			fixture: filepath.Join("plan", "uses.yaml"),
			want: []Warning{
				{Pointer: "#/paths/~1bad/get/responses/99", Line: 31, Op: "GET /bad", Msg: "response 99 skipped: liar serves statuses 200 to 599"},
				{Pointer: "#/paths/~1number~1/get", Line: 24, Op: "GET /number/", Msg: "another path already declares GET /number", Skipped: true},
			},
			text: []string{
				"GET /bad: response 99 skipped: liar serves statuses 200 to 599",
				"skipped GET /number/: another path already declares GET /number",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			_, got := analyzeFixture(t, tt.fixture)
			if !slices.Equal(got, tt.want) {
				t.Errorf("warnings =\n%#v\nwant\n%#v", got, tt.want)
			}
			for i, w := range got {
				if i < len(tt.text) && w.String() != tt.text[i] {
					t.Errorf("warning %d prints %q, want %q", i, w, tt.text[i])
				}
			}
		})
	}
}

// TestPlanServesOnePathOfEachShape checks that liar serves one path for paths that differ
// only in the names of their parameters, because liar's router sees them as one route. It
// serves the path with the most operations, or the first path if there is a tie. It leaves
// out each other path and names it.
func TestPlanServesOnePathOfEachShape(t *testing.T) {
	t.Parallel()
	p, warnings := analyzeFixture(t, filepath.Join("plan", "same-shape.yaml"))
	var served []string
	for _, rf := range p.routes {
		served = append(served, rf.paths...)
	}
	slices.Sort(served)
	if want := []string{"/deployments/{idOrUrl}", "/teams/{a}/members/{b}"}; !slices.Equal(served, want) {
		t.Errorf("served %v, want %v", served, want)
	}
	var got []string
	for _, w := range warnings {
		got = append(got, w.String())
	}
	want := []string{
		"skipped path /deployments/{id}: it differs from /deployments/{idOrUrl} only in its parameters' names, and liar's router matches a parameter by its place, so only /deployments/{idOrUrl} is served",
		"skipped path /teams/{x}/members/{y}: it differs from /teams/{a}/members/{b} only in its parameters' names, and liar's router matches a parameter by its place, so only /teams/{a}/members/{b} is served",
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, w) }) {
			t.Errorf("warnings %q lack %q", got, w)
		}
	}
	// Before, an import that kept both paths wrote a router that did not load.
	if _, _, err := serveSpec(parseFixture(t, filepath.Join("plan", "same-shape.yaml")), Options{}, t.TempDir()); err != nil {
		t.Errorf("the mock does not load: %v", err)
	}
}

// TestErrorField checks which property of a shared error schema holds liar's own error
// message. Each schema in the fixture is named for the answer.
func TestErrorField(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(parseFixture(t, filepath.Join("plan", "error-fields.yaml")))
	if err := a.addModels(); err != nil {
		t.Fatal(err)
	}
	a.planModels()
	want := map[string]string{
		"MessageNamedBeatsFirst": "message",
		"DetailWithoutCase":      "Detail",
		"FirstRequiredString":    "reason",
		"ConstrainedSkipped":     "text",
		"FromAllOf":              "title",
		"NoneRequired":           "",
		"NoneAString":            "",
		"NoneNotAnObject":        "",
	}
	for name, field := range want {
		m := a.models[name]
		if m == nil {
			t.Fatalf("no model %s", name)
		}
		if got := a.errorField(m); got != field {
			t.Errorf("%s: errorField = %q, want %q", name, got, field)
		}
	}
}

// TestErrorFill checks what at() in lib/errors.jsonnet sets in a shared error schema. Each
// schema in the fixture is named for the answer.
func TestErrorFill(t *testing.T) {
	t.Parallel()
	a := newAnalyzer(parseFixture(t, filepath.Join("plan", "error-fill.yaml")))
	if err := a.addModels(); err != nil {
		t.Fatal(err)
	}
	a.planModels()
	want := map[string]errorFill{
		"CodeAndMessage":              {code: "code", message: "message"},
		"ExamplesKept":                {},
		"SchemaExampleKept":           {},
		"MessageOnlyWhereCodeIsGiven": {message: "message"},
		"ErrorCodeAndDetail":          {code: "error_code", message: "detail"},
		"NoConstrainedCode":           {message: "message"},
		"NoIntegerCode":               {message: "message"},
		"StatusAndTitle":              {message: "title", status: "status"},
		"NoPinnedStatus":              {message: "title"},
	}
	for name, fill := range want {
		m := a.models[name]
		if m == nil {
			t.Fatalf("no model %s", name)
		}
		if got := a.errorFillOf(m, a.errorField(m)); got != fill {
			t.Errorf("%s: errorFillOf = %+v, want %+v", name, got, fill)
		}
	}
}

// TestErrorCodeAndMessage checks the code and message of an error response. The code is the
// name of the status. The message is the first sentence of the description in the spec. If the
// spec gives no description, or one that is too long, the message is the name of the status.
func TestErrorCodeAndMessage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status            int
		description       string
		code, wantMessage string
	}{
		{404, "No order has this id.", "not_found", "No order has this id."},
		{400, "The body is invalid. See the errors field.", "bad_request", "The body is invalid."},
		{400, "first line\nsecond line", "bad_request", "first line"},
		{422, "", "unprocessable_content", "Unprocessable Content"},
		{413, strings.Repeat("too long ", 20), "content_too_large", "Content Too Large"},
		{418, "", "im_a_teapot", "I'm a teapot"},
		{414, "", "uri_too_long", "URI Too Long"},
		{499, "", "status_499", "Status 499"},
	}
	for _, c := range cases {
		if got := errorCode(c.status); got != c.code {
			t.Errorf("errorCode(%d) = %q, want %q", c.status, got, c.code)
		}
		if got := errorMessage(c.status, c.description); got != c.wantMessage {
			t.Errorf("errorMessage(%d, %q) = %q, want %q", c.status, c.description, got, c.wantMessage)
		}
	}
}

// TestListFiltersOnlyByValuesAFieldHolds checks which query parameters named like a field filter
// a list. A parameter filters only if a record's field can hold a value it sends. A parameter
// whose values are only the ways a sort goes is a direction, unless the field's enum lists them.
func TestListFiltersOnlyByValuesAFieldHolds(t *testing.T) {
	t.Parallel()
	p, _ := analyzeFixture(t, filepath.Join("stateful-sorts", "openapi.yaml"))
	tests := []struct {
		pattern     string
		wantFilters []listFilter
	}{
		{pattern: "/chapters"},
		{pattern: "/views", wantFilters: []listFilter{{name: "direction"}}},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			_, o := findOp(t, p, "GET", tt.pattern)
			def := o.responses[slices.IndexFunc(o.responses, func(r response) bool { return r.key == o.defaultKey })]
			rv, ok := def.body.(recordsValue)
			if !ok {
				t.Fatalf("default response = %#v, want a list of records", def.body)
			}
			if !slices.Equal(rv.filters, tt.wantFilters) {
				t.Errorf("filters = %v, want %v", rv.filters, tt.wantFilters)
			}
		})
	}
}
