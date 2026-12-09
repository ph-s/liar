package openapi

import (
	"context"
	"math"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// TestServedUnder holds the base path to these rules. It is the first server's path, with its
// variables at their defaults. A server that cannot give a path gives none. If servers
// disagree, a warning says which one was used.
func TestServedUnder(t *testing.T) {
	t.Parallel()
	server := func(url string, vars map[string]any) any {
		s := map[string]any{"url": url}
		if vars != nil {
			s["variables"] = vars
		}
		return s
	}
	tests := []struct {
		name        string
		servers     []any
		wantBase    string
		wantWarning string
	}{
		{name: "no servers", wantBase: ""},
		{name: "a full URL contributes its path", servers: []any{server("https://petstore3.swagger.io/api/v3", nil)}, wantBase: "/api/v3"},
		{name: "a relative URL", servers: []any{server("/api/v3/", nil)}, wantBase: "/api/v3"},
		{name: "a relative URL with no slash", servers: []any{server("api", nil)}, wantBase: "/api"},
		{name: "a host alone is served from /", servers: []any{server("https://example.com", nil)}, wantBase: ""},
		{name: "variables take their defaults", servers: []any{server("{scheme}://x.example.com/{v}", map[string]any{
			"scheme": map[string]any{"default": "https"}, "v": map[string]any{"default": "v2"},
		})}, wantBase: "/v2"},
		{name: "a variable with no default gives no base", servers: []any{server("https://x/{v}", map[string]any{"v": map[string]any{}})},
			wantBase: "", wantWarning: "server variable {v} has no default"},
		{name: "a path a pattern cannot hold gives no base", servers: []any{server("https://x/a//b", nil)}, wantBase: "/a//b"[:0], wantWarning: "not one liar's router can serve"},
		{name: "servers that disagree name the first", servers: []any{server("https://x/v1", nil), server("https://y/beta", nil)},
			wantBase: "/v1", wantWarning: "every path is served under /v1, the first server's"},
		{name: "servers that agree say nothing", servers: []any{server("https://x/v1", nil), server("http://localhost:8080/v1", nil)}, wantBase: "/v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := map[string]any{}
			if tt.servers != nil {
				root["servers"] = tt.servers
			}
			a := &analyzer{spec: &Spec{root: root}}
			_, base := a.servedUnder()
			if base != tt.wantBase {
				t.Errorf("base = %q, want %q", base, tt.wantBase)
			}
			switch {
			case tt.wantWarning == "" && len(a.warnings) > 0:
				t.Errorf("warnings = %v, want none", a.warnings)
			case tt.wantWarning != "" && (len(a.warnings) != 1 || !strings.Contains(a.warnings[0].Msg, tt.wantWarning)):
				t.Errorf("warnings = %v, want one saying %q", a.warnings, tt.wantWarning)
			}
		})
	}
}

// TestServedType holds that a response names its Content-Type only if application/json, the
// server's default, would not do.
func TestServedType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		mt     string
		isJSON bool
		want   string
	}{
		{"application/json", true, ""},
		{"application/json; charset=utf-8", true, ""},
		{"*/*", true, ""},
		{"application/problem+json", true, "application/problem+json"},
		{"text/json", true, "text/json"},
		{"text/plain", false, "text/plain"},
		{"", false, ""},
	}
	for _, tt := range tests {
		if got := servedType(tt.mt, tt.isJSON); got != tt.want {
			t.Errorf("servedType(%q) = %q, want %q", tt.mt, got, tt.want)
		}
	}
}

// TestPlanAnswersDeclaredHeaders holds that a declared header is answered with its example, or
// else with a value drawn from its schema as a string. A header that the server sets itself is
// left out, with a warning.
func TestPlanAnswersDeclaredHeaders(t *testing.T) {
	t.Parallel()
	p, _ := analyzeFixture(t, filepath.Join("keywords", "openapi.yaml"))
	_, o := findOp(t, p, "GET", "/accounts")
	got := map[string]value{}
	for _, h := range o.responses[0].headers {
		got[h.name] = h.v
	}
	if got["X-Page"] != (litValue{"1"}) {
		t.Errorf("X-Page = %#v, want its example as a string", got["X-Page"])
	}
	if sv, ok := got["X-Total-Count"].(stringValue); !ok || sv.v.(betweenValue).lo != 0 {
		t.Errorf("X-Total-Count = %#v, want a number drawn from 0, as a string", got["X-Total-Count"])
	}

	p, warnings := analyzeFixture(t, filepath.Join("plan", "marks.yaml"))
	_, o = findOp(t, p, "GET", "/users")
	for _, h := range o.responses[0].headers {
		if h.name == "Content-Length" {
			t.Errorf("Content-Length is answered: %#v", h.v)
		}
	}
	if !slices.ContainsFunc(warnings, func(w Warning) bool { return strings.Contains(w.Msg, "header Content-Length left out") }) {
		t.Errorf("warnings = %v, want one naming Content-Length", warnings)
	}
	_, problem := findOp(t, analyzePlan(t, "keywords"), "POST", "/accounts")
	for _, r := range problem.responses {
		if r.key == "422" && (len(r.headers) != 1 || r.headers[0] != header{"Content-Type", litValue{"application/problem+json"}}) {
			t.Errorf("422 headers = %#v, want its declared problem+json", r.headers)
		}
	}
}

func analyzePlan(t *testing.T, fixture string) *Plan {
	t.Helper()
	p, _ := analyzeFixture(t, filepath.Join(fixture, filepath.Base(specFile(t, filepath.Join(fixtures, fixture)))))
	return p
}

// TestDrawnStringsHoldTheirSchema holds that a drawn string is as long as its schema allows.
// If RE2 can read a pattern, a string found for the pattern matches it.
func TestDrawnStringsHoldTheirSchema(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		schema map[string]any
		want   string // a regexp that all of the value's possible strings match; "" for a literal
		lit    string
	}{
		{name: "no bounds keeps the label", schema: map[string]any{"type": "string"}, want: `^name-[0-9]{1,4}$`},
		{name: "a maxLength cuts the name", schema: map[string]any{"type": "string", "maxLength": 6.0}, want: `^nam[0-9]{3}$`},
		{name: "a minLength pads it", schema: map[string]any{"type": "string", "minLength": 12.0}, want: `^name-xxxx[0-9]{3}$`},
		{name: "room for digits alone", schema: map[string]any{"type": "string", "maxLength": 2.0}, want: `^[0-9]{2}$`},
		{name: "no room at all", schema: map[string]any{"type": "string", "maxLength": 0.0}, lit: ""},
		{name: "a format that does not fit is a label", schema: map[string]any{"type": "string", "format": "uuid", "maxLength": 8.0}, want: `^name-[0-9]{3}$`},
		{name: "a pattern", schema: map[string]any{"type": "string", "pattern": `^[A-Z]{3}-\d{2}$`}, lit: "AAA-00"},
		{name: "a pattern stretched to its minLength", schema: map[string]any{"type": "string", "pattern": `^[a-z]+$`, "minLength": 4.0}, lit: "aaaa"},
		{name: "an alternation takes its first branch", schema: map[string]any{"type": "string", "pattern": `^(red|green)$`}, lit: "red"},
		{name: "a negated class", schema: map[string]any{"type": "string", "pattern": `^[^0-9]$`}, lit: "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := drawString(tt.schema, routeSeed, "name")
			lo, hi := lengths(tt.schema)
			switch v := v.(type) {
			case litValue:
				if tt.want != "" || v.v != tt.lit {
					t.Errorf("value = %#v, want the literal %q", v.v, tt.lit)
				}
			case labelValue, formatValue:
				for _, n := range []int64{0, 1, 9, 99, 999, 1000} {
					s := sample(v, n)
					if !regexp.MustCompile(tt.want).MatchString(s) || !fits(utf8.RuneCountInString(s), lo, hi) {
						t.Errorf("value %#v draws %q, want it to match %s within %d..%d", v, s, tt.want, lo, hi)
					}
				}
			default:
				t.Errorf("value = %#v", v)
			}
		})
	}
	if _, ok := patternString(`^(?!admin)[a-z]+$`, 0, -1); ok {
		t.Error("a lookahead, which RE2 cannot read, found a string")
	}
}

// sample returns the string that a drawn string value gives when n is drawn. It clamps n to
// the value's range.
func sample(v value, n int64) string {
	switch v := v.(type) {
	case labelValue:
		n = max(v.n.lo, min(n, v.n.hi))
		return v.prefix + itoa(n)
	case formatValue:
		// The formats that sizedLabel makes end in %0<digits>d.
		n = max(v.n.lo, min(n, v.n.hi))
		at := strings.LastIndex(v.format, "%0")
		s := itoa(n)
		for len(s) < atoi(v.format[at+2:len(v.format)-1]) {
			s = "0" + s
		}
		return strings.ReplaceAll(v.format[:at], "%%", "%") + s
	}
	return ""
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// TestDrawnNumbersHoldTheirSchema holds that a drawn number is inside its bounds and a
// multiple of multipleOf. It is drawn where whole numbers fit, and written out where only a
// fraction fits.
func TestDrawnNumbersHoldTheirSchema(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		schema map[string]any
		want   value
	}{
		{name: "no bounds", schema: map[string]any{"type": "integer"}, want: betweenValue{routeSeed, 1, 1000}},
		{name: "an integer multipleOf", schema: map[string]any{"type": "integer", "multipleOf": 5.0, "minimum": 12.0, "maximum": 40.0},
			want: scaledValue{betweenValue{routeSeed, 3, 8}, 5}},
		{name: "a fractional multipleOf", schema: map[string]any{"type": "number", "multipleOf": 0.25, "minimum": 1.0, "exclusiveMaximum": 2.0}, want: litValue{1.0}},
		// 0.07 / 0.01 is 7.000000000000001, so the validator refuses 0.07. 0.08 / 0.01 is 8.
		{name: "the first multiple the validator's own test admits", schema: map[string]any{"type": "number", "multipleOf": 0.01, "minimum": 0.07}, want: litValue{0.08}},
		{name: "no whole number fits", schema: map[string]any{"type": "number", "exclusiveMinimum": 0.0, "exclusiveMaximum": 1.0}, want: litValue{0.5}},
		{name: "3.0's boolean exclusive bounds", schema: map[string]any{"type": "integer", "minimum": 0.0, "exclusiveMinimum": true, "maximum": 3.0, "exclusiveMaximum": true},
			want: betweenValue{routeSeed, 1, 2}},
		{name: "one value fits", schema: map[string]any{"type": "integer", "minimum": 4.0, "maximum": 4.0}, want: litValue{4.0}},
		// This range is wider than the 2^53 that rand.between draws from. The first thousand
		// values hold it.
		{name: "an int64's range from 0", schema: map[string]any{"type": "integer", "format": "int64", "minimum": 0.0, "maximum": 9223372036854775807.0},
			want: betweenValue{routeSeed, 0, 999}},
		{name: "an int64's whole range", schema: map[string]any{"type": "integer", "minimum": -9223372036854775808.0, "maximum": 9223372036854775807.0},
			want: betweenValue{routeSeed, -9223372036854775808, -9223372036854774809}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := numberValue(tt.schema, routeSeed)
			if expr(got) != expr(tt.want) {
				t.Errorf("numberValue = %s, want %s", expr(got), expr(tt.want))
			}
			if lit, ok := got.(litValue); ok && !rangeOf(tt.schema).admits(lit.v.(float64)) {
				t.Errorf("%v is not admitted by its own schema", lit.v)
			}
		})
	}
}

// TestDrawnArraysAndMaps holds that an array is as long as minItems asks and maxItems allows.
// Unique items of a small set are taken in turn. A map gets one entry.
func TestDrawnArraysAndMaps(t *testing.T) {
	t.Parallel()
	d := drawer{a: &analyzer{spec: &Spec{root: map[string]any{}}, models: map[string]*model{}}}
	tests := []struct {
		name   string
		schema map[string]any
		want   string
	}{
		{name: "one item by default", schema: map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 0.0, "maximum": 9.0}},
			want: "[rand.between(0, 0, 9)]"},
		{name: "minItems items, each from a seed of its own", schema: map[string]any{"type": "array", "minItems": 3.0, "items": map[string]any{"type": "integer", "minimum": 0.0, "maximum": 9.0}},
			want: "[rand.between(0, 0, 9), rand.between(rand.derive(0, 1), 0, 9), rand.between(rand.derive(0, 2), 0, 9)]"},
		{name: "maxItems 0", schema: map[string]any{"type": "array", "maxItems": 0.0, "items": map[string]any{"type": "string"}}, want: "[]"},
		{name: "unique items of an enum", schema: map[string]any{"type": "array", "minItems": 2.0, "uniqueItems": true, "items": map[string]any{"enum": []any{"a", "b", "c"}}},
			want: "[\n  \"a\",\n  \"b\"\n]"},
		{name: "unique booleans", schema: map[string]any{"type": "array", "minItems": 2.0, "uniqueItems": true, "items": map[string]any{"type": "boolean"}},
			want: "[\n  true,\n  false\n]"},
		{name: "a map", schema: map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "boolean"}},
			want: "{\n\"additionalProp1\": rand.pick(rand.derive(0, 1), [true,false]),\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, _ := d.value(tt.schema, routeSeed, "x", 0)
			if got := expr(v); got != tt.want {
				t.Errorf("value = %s, want %s", got, tt.want)
			}
		})
	}
}

// TestPlanFollowsADiscriminator holds that each value of a discriminator chooses its
// alternative, by the discriminator's mapping or by the name of the component that an
// alternative refers to. new() picks one by the value that a record holds.
func TestPlanFollowsADiscriminator(t *testing.T) {
	t.Parallel()
	p := analyzePlan(t, "keywords")
	pet := modelNamed(t, p, "Pet")
	if pet.choose != "kind" || len(pet.choices) != 2 || pet.choices[0].is != "cat" || pet.choices[1].is != "dog" {
		t.Fatalf("Pet chooses %q by %+v, want kind: cat, then dog", pet.choose, pet.choices)
	}
	if nv, ok := pet.choices[1].v.(newValue); !ok || nv.model.name != "Dog" {
		t.Errorf("dog draws %#v, want Dog.new", pet.choices[1].v)
	}
	schema := obj(p.schemas[pet.stem])
	if _, has := schema["oneOf"]; has {
		t.Errorf("schema/Pet.json keeps its oneOf, which a body would be checked against whole: %v", schema)
	}
	all := asList(schema["allOf"])
	if len(all) != 2 || obj(obj(all[1])["then"])["$ref"] != "Dog.json" {
		t.Errorf("schema/Pet.json allOf = %v, want an if/then per value, dog's to Dog.json", all)
	}
	if req := asList(schema["required"]); !containsValue(req, "kind") {
		t.Errorf("schema/Pet.json does not require kind: %v", schema)
	}
	// features30's Person names a discriminator beside no oneOf, so the discriminator is left
	// as it is.
	if person := modelNamed(t, analyzePlan(t, "features30"), "Person"); person.choose != "" {
		t.Errorf("Person chooses by %q, want nothing chosen", person.choose)
	}
}

// TestPlanReadsReadOnlyAndWriteOnly covers readOnly and writeOnly. A request body need not
// send a readOnly field. A served record need not hold a writeOnly field. No drawn value or
// seed record holds a writeOnly field.
func TestPlanReadsReadOnlyAndWriteOnly(t *testing.T) {
	t.Parallel()
	p := analyzePlan(t, "keywords")
	account := modelNamed(t, p, "Account")
	if !slices.Equal(account.readOnly, []string{"id"}) || !slices.Equal(account.writeOnly, []string{"password"}) {
		t.Errorf("Account readOnly %v, writeOnly %v; want [id], [password]", account.readOnly, account.writeOnly)
	}
	rf, post := findOp(t, p, "POST", "/accounts")
	if post.body == nil || rf.schemas[0].ignoring != "readOnly" {
		t.Errorf("POST /accounts checks its body against %+v, want it to ignore readOnly", rf.schemas)
	}
	for _, d := range p.data {
		if d.model.name == "Account" && d.schema.ignoring != "writeOnly" {
			t.Errorf("data/Account.json is checked against %+v, want it to ignore writeOnly", d.schema)
		}
	}
	if strings.Contains(expr(account.value), "password") {
		t.Errorf("Account's value draws a password: %s", expr(account.value))
	}
	// petstore marks nothing, so nothing is wrapped.
	for _, rf := range analyzePlan(t, "petstore3").routes {
		for _, b := range rf.schemas {
			if b.ignoring != "" {
				t.Errorf("routes/%s.jsonnet ignores %s in %s", rf.name, b.ignoring, b.root)
			}
		}
	}

	p, warnings := analyzeFixture(t, filepath.Join("plan", "marks.yaml"))
	for _, d := range p.data {
		for _, r := range d.records {
			if _, has := obj(r)["password"]; has {
				t.Errorf("a seed record keeps the example's writeOnly password: %v", r)
			}
		}
	}
	for _, want := range []string{"nick: no string was found to match its pattern", "X-Trace: no string was found", "server variable {base} has no default"} {
		if !slices.ContainsFunc(warnings, func(w Warning) bool { return strings.Contains(w.String(), want) }) {
			t.Errorf("warnings = %v, want one saying %q", warnings, want)
		}
	}
}

// TestPlanChecksParameters holds that a parameter is checked where something about it can
// fail. It is refused with the status that a body would get, or with the 404 that a path
// parameter's operation declares instead of a 400.
func TestPlanChecksParameters(t *testing.T) {
	t.Parallel()
	pet := analyzePlan(t, "petstore3")
	kw := analyzePlan(t, "keywords")
	tests := []struct {
		plan            *Plan
		method, pattern string
		want            []paramCheck // name, in, required, typ, array, explode, delimiter, invalid
	}{
		{pet, "GET", "/pet/findByStatus", []paramCheck{{in: "query", name: "status", required: true, typ: "string", invalid: "400"}}},
		{pet, "GET", "/pet/findByTags", []paramCheck{{in: "query", name: "tags", required: true, typ: "string", array: true, explode: true, invalid: "400"}}},
		// A path parameter is refused as a missing record is, whatever else the operation
		// declares. This one declares a 400 and a 404. The next two declare a 400 and no 404.
		{pet, "GET", "/pet/{petId}", []paramCheck{{in: "path", name: "petId", typ: "integer", invalid: "404"}}},
		// name and status are strings, and any value is valid for them, so nothing is checked.
		{pet, "POST", "/pet/{petId}", []paramCheck{{in: "path", name: "petId", typ: "integer", invalid: "404"}}},
		// Its api_key header is an optional string, so it is not checked either.
		{pet, "DELETE", "/pet/{petId}", []paramCheck{{in: "path", name: "petId", typ: "integer", invalid: "404"}}},
		{kw, "GET", "/accounts", []paramCheck{
			{in: "query", name: "roles", typ: "string", array: true, delimiter: ",", invalid: "400"},
			{in: "header", name: "X-Tenant", required: true, typ: "string", invalid: "400"},
		}},
		{kw, "GET", "/accounts/{accountId}", []paramCheck{{in: "path", name: "accountId", typ: "integer", invalid: "404"}}},
		{kw, "PATCH", "/accounts/{accountId}", []paramCheck{{in: "path", name: "accountId", typ: "integer", invalid: "404"}}},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.pattern, func(t *testing.T) {
			_, o := findOp(t, tt.plan, tt.method, tt.pattern)
			var got []paramCheck
			for _, c := range o.params {
				c.schema, c.deps = nil, nil
				got = append(got, c)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("params = %+v\nwant     %+v", got, tt.want)
			}
		})
	}
}

func TestArrayStyle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		prm           map[string]any
		wantExplode   bool
		wantDelimiter string
	}{
		{map[string]any{"in": "query"}, true, ""},
		{map[string]any{"in": "query", "explode": false}, false, ","},
		{map[string]any{"in": "query", "style": "spaceDelimited", "explode": false}, false, " "},
		{map[string]any{"in": "query", "style": "pipeDelimited", "explode": false}, false, "|"},
		{map[string]any{"in": "header"}, false, ","},
		{map[string]any{"in": "path", "explode": true}, false, ","},
	}
	for _, tt := range tests {
		if explode, delimiter := arrayStyle(tt.prm); explode != tt.wantExplode || delimiter != tt.wantDelimiter {
			t.Errorf("arrayStyle(%v) = %v, %q; want %v, %q", tt.prm, explode, delimiter, tt.wantExplode, tt.wantDelimiter)
		}
	}
}

// TestRouterMountsTheBasePath holds that, under a base path, the spec's / is served at the
// base itself and every other path is served below it.
func TestRouterMountsTheBasePath(t *testing.T) {
	t.Parallel()
	ok := map[string]any{"responses": map[string]any{"200": map[string]any{"description": "ok"}}}
	spec := &Spec{root: map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]any{"title": "Root", "version": "1"},
		"servers": []any{map[string]any{"url": "https://example.com/v1/"}},
		"paths":   map[string]any{"/": map[string]any{"get": ok}, "/things": map[string]any{"get": ok}},
	}}
	res, err := Generate(spec, Options{Source: "root.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for path, b := range res.Files {
		testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(path)), string(b))
	}
	testutil.WriteFile(t, filepath.Join(dir, "keys.jsonnet"), "std.objectFields(import 'liar.jsonnet')")
	vm, err := eval.New(eval.Options{RouterPath: filepath.Join(dir, "keys.jsonnet")})
	if err != nil {
		t.Fatal(err)
	}
	got, err := vm.EvaluateWith(context.Background(), nil)
	if err != nil {
		t.Fatalf("evaluating the router: %v\n%s", err, res.Files["liar.jsonnet"])
	}
	if want := `["/v1","/v1/things"]`; !testutil.SameJSON(t, string(got), want) {
		t.Errorf("the router serves %s, want %s", got, want)
	}
}

// TestDrawnAllOfKeepsItsOwnFields holds that a schema that is allOf other schemas and also
// declares fields draws both. The fields it declares are required of its values as much as the
// branches' fields are.
func TestDrawnAllOfKeepsItsOwnFields(t *testing.T) {
	t.Parallel()
	spec := &Spec{root: map[string]any{"openapi": "3.1.0"}}
	d := drawer{a: newAnalyzer(spec)}
	schema := map[string]any{
		"allOf":      []any{map[string]any{"type": "object", "required": []any{"href"}, "properties": map[string]any{"href": map[string]any{"type": "string", "example": "/x"}}}},
		"properties": map[string]any{"rel": map[string]any{"type": "string", "enum": []any{"self"}}},
		"required":   []any{"rel"},
	}
	v, _ := d.value(schema, routeSeed, "", 0)
	got := expr(v)
	for _, want := range []string{`"href": "/x"`, `"rel": "self"`} {
		if !strings.Contains(got, want) {
			t.Errorf("drawn value %s lacks %s", got, want)
		}
	}
}

// TestDrawnAllOfSkipsABranchThatSaysNothing holds that an allOf branch that says nothing about
// the value, such as a description alone, adds nothing to it. A null drawn for that branch
// could not be added to the other branches' objects.
func TestDrawnAllOfSkipsABranchThatSaysNothing(t *testing.T) {
	t.Parallel()
	spec := &Spec{root: map[string]any{"openapi": "3.1.0"}}
	d := drawer{a: newAnalyzer(spec)}
	schema := map[string]any{"allOf": []any{
		map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string", "example": "x"}}},
		map[string]any{"description": "says nothing of the value"},
		map[string]any{"type": "object"},
	}}
	v, _ := d.value(schema, routeSeed, "", 0)
	if got := expr(v); strings.Contains(got, "null") {
		t.Errorf("drawn value %s adds a null", got)
	}
}

// TestSaturatingInt64 holds that a whole float64 outside the int64 range clamps to the nearest
// end of that range on every platform. A plain conversion leaves the result to the platform.
func TestSaturatingInt64(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   float64
		want int64
	}{
		{0, 0},
		{-999, -999},
		{1 << 53, 1 << 53},
		{math.MaxInt64, math.MaxInt64}, // a float64 rounds it up to 2^63
		{1e30, math.MaxInt64},
		{math.MinInt64, math.MinInt64},
		{-1e30, math.MinInt64},
	}
	for _, tt := range tests {
		if got := saturatingInt64(tt.in); got != tt.want {
			t.Errorf("saturatingInt64(%g) = %d, want %d", tt.in, got, tt.want)
		}
	}
}
