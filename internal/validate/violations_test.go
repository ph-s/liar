package validate

import (
	"sort"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// The corpus is committed schemas, not fixtures written for the test.
// examples/validate/schema/order.json is the schema that a route actually
// validates requests against. This walk exists to report on that shape.
var (
	orderSchema      = testutil.RootPath("examples/validate/schema/order.json")
	defsSchema       = "testdata/defs.schema.json"
	combinatorSchema = "testdata/combinator.schema.json"
	manySchema       = "testdata/many-failures.schema.json"
	bundleSchema     = "testdata/bundle.schema.json"
)

// paths returns the instance location of each violation. This package produces
// the location. The message after it is the library's own wording, which a
// dependency update may change. One case below pins the whole string, so the
// "<path>: <message>" shape is still covered.
func paths(violations []string) []string {
	out := make([]string, 0, len(violations))
	for _, v := range violations {
		path, _, found := strings.Cut(v, ": ")
		if !found {
			out = append(out, v)
			continue
		}
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func TestViolations(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		schema   string
		instance string
		want     []string
	}{
		{
			name:     "a valid instance has none",
			schema:   orderSchema,
			instance: `{"userId":1,"total":6900,"lines":[{"sku":"SKU-1003","qty":2}]}`,
			want:     nil,
		},
		{
			name:     "a missing field and a wrong type are both reported",
			schema:   orderSchema,
			instance: `{"total":6900,"lines":[{"sku":"SKU-1003","qty":"two"}]}`,
			want:     []string{"$", "$.lines[0].qty"},
		},
		{
			name:     "every missing required property is named on its own",
			schema:   orderSchema,
			instance: `{"lines":[{"sku":"SKU-1003","qty":2}]}`,
			want:     []string{"$", "$"},
		},
		{
			name:     "an unexpected field is an own-level failure",
			schema:   orderSchema,
			instance: `{"userId":1,"total":6900,"lines":[{"sku":"A","qty":1}],"discount":"X"}`,
			want:     []string{"$"},
		},
		{
			name:     "a failure is located in the array element that caused it",
			schema:   orderSchema,
			instance: `{"userId":1,"total":1,"lines":[{"sku":"A","qty":1},{"sku":"B","qty":0}]}`,
			want:     []string{"$.lines[1].qty"},
		},
		{
			name:     "an own-level failure and a child failure are both reported",
			schema:   orderSchema,
			instance: `{"userId":1,"total":-5,"lines":[]}`,
			want:     []string{"$.lines", "$.total"},
		},
		{
			name:     "a non-object instance fails at the root",
			schema:   orderSchema,
			instance: `"whatever"`,
			want:     []string{"$"},
		},
		{
			name:     "a $ref into $defs is walked through, at the instance's own path",
			schema:   defsSchema,
			instance: `{"order":{"total":-1}}`,
			want:     []string{"$.order", "$.order.total"},
		},
		{
			name:     "a $ref to another bundled file is walked through by its $id",
			schema:   bundleSchema,
			instance: `{"name":"rex","category":{"id":"x"},"tags":[{"id":1},{"id":"y"}]}`,
			want:     []string{"$.category", "$.category.id", "$.tags[1].id"},
		},
		{
			name:     "an anyOf nothing satisfies is one violation, at its own path",
			schema:   combinatorSchema,
			instance: `{"id":true}`,
			want:     []string{"$.id"},
		},
		{
			name:     "every part of an allOf is reported, and what two parts both refuse once",
			schema:   manySchema,
			instance: `{"a":1,"f":"x"}`,
			want:     []string{"$.a", "$.f"},
		},
		{
			name:     "an anyOf's alternatives are one violation between them",
			schema:   manySchema,
			instance: `{"either":{"a":1,"g":"x"}}`,
			want:     []string{"$.either"},
		},
		{
			name:     "a oneOf that two alternatives accept is a violation",
			schema:   manySchema,
			instance: `{"exactlyOne":{}}`,
			want:     []string{"$.exactlyOne"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sch := compileFile(t, tt.schema)
			got := sch.Violations(decode(t, tt.instance))
			if len(got) != len(tt.want) {
				t.Fatalf("got %d violation(s), want %d:\n%s", len(got), len(tt.want), strings.Join(got, "\n"))
			}
			gotPaths := paths(got)
			for i := range tt.want {
				if gotPaths[i] != tt.want[i] {
					t.Errorf("violation %d is at %q, want %q\nall:\n%s", i, gotPaths[i], tt.want[i], strings.Join(got, "\n"))
				}
			}
		})
	}
}

// This test pins one message verbatim. The message is the path that this
// package computes, then the library's own words, separated by ": ". The
// library's "validating root: " prefix is removed. The library owns all the
// other wording.
func TestViolationMessageIsThePathThenTheLibrarysOwnWords(t *testing.T) {
	t.Parallel()
	sch := compileFile(t, orderSchema)
	got := sch.Violations(decode(t, `{"userId":1,"total":6900,"lines":[{"sku":"SKU-1","qty":"two"}]}`))
	want := `$.lines[0].qty: type: two has type "string", want "integer"`
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %q, want exactly [%q]", got, want)
	}
}

// This test pins the whole message for an anyOf and a oneOf. It lists the
// alternatives in order, each with the violations the walk finds in it. The
// paths start at the combinator's own node (@). A caller can then replace the
// leading $ of a violation and leave no $ inside it that means another place.
func TestViolationsSayWhatEachAlternativeRefuses(t *testing.T) {
	t.Parallel()
	sch := compileFile(t, manySchema)
	tests := []struct {
		name     string
		instance string
		want     string
	}{
		{"anyOf", `{"either":{"a":1,"g":"x"}}`, `$.either: anyOf: none of its 2 alternatives accepts it: ` +
			`alternative 0 (@.a: type: 1 has type "integer", want "string"), ` +
			`alternative 1 (@.a: type: 1 has type "integer", want "string"; @.g: type: x has type "string", want "integer")`},
		{"anyOf, the node itself", `{"either":5}`, `$.either: anyOf: none of its 2 alternatives accepts it: ` +
			`alternative 0 (@: type: 5 has type "integer", want "object"), ` +
			`alternative 1 (@: type: 5 has type "integer", want "object")`},
		{"oneOf, none", `{"exactlyOne":{"a":1}}`, `$.exactlyOne: oneOf: none of its 2 alternatives accepts it: ` +
			`alternative 0 (@.a: type: 1 has type "integer", want "string"), ` +
			`alternative 1 (@.a: type: 1 has type "integer", want "string")`},
		{"oneOf, two", `{"exactlyOne":{}}`, `$.exactlyOne: oneOf: alternatives 0, 1 each accept it, and exactly one may`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sch.Violations(decode(t, tt.instance))
			if len(got) != 1 || got[0] != tt.want {
				t.Errorf("Violations = %q, want exactly [%q]", got, tt.want)
			}
		})
	}
}

// Violations must never disagree with the library about whether an instance
// holds. An empty result must mean the same as a nil error. Otherwise a route
// would accept a body that the schema rejects.
func TestViolationsAgreeWithTheLibrary(t *testing.T) {
	t.Parallel()
	instances := []string{
		`{"userId":1,"total":6900,"lines":[{"sku":"SKU-1003","qty":2}]}`,
		`{"total":6900,"lines":[{"sku":"SKU-1003","qty":"two"}]}`,
		`{"userId":1,"total":-5,"lines":[]}`,
		`"whatever"`,
		`[]`,
		`null`,
	}
	sch := compileFile(t, orderSchema)
	for _, in := range instances {
		instance := decode(t, in)
		valid := sch.resolved.Validate(instance) == nil
		none := len(sch.Violations(instance)) == 0
		if valid != none {
			t.Errorf("%s: the library says valid=%v but Violations says valid=%v", in, valid, none)
		}
	}
}

// A walk that stops at maxDepth must say so in words. It once printed the
// error it had, which at that point is nil.
func TestViolationsNamesTheDepthLimit(t *testing.T) {
	t.Parallel()
	schema := map[string]any{
		"$ref": "#/$defs/node",
		"$defs": map[string]any{
			"node": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"next": map[string]any{"$ref": "#/$defs/node"},
					"leaf": map[string]any{"type": "string"},
				},
			},
		},
	}
	// The instance is deeper than the walk goes. The only mistake is at the
	// bottom.
	var instance any = map[string]any{"leaf": 1}
	for range 2 * maxDepth {
		instance = map[string]any{"next": instance}
	}

	sch, err := CompileValue(schema)
	if err != nil {
		t.Fatal(err)
	}
	got := sch.Violations(instance)
	if len(got) == 0 {
		t.Fatal("no violations for an instance that is invalid at its bottom")
	}
	for _, v := range got {
		if strings.Contains(v, "<nil>") {
			t.Errorf("violation %q has the nil error in it", v)
		}
	}
	last := got[len(got)-1]
	if !strings.Contains(last, "more than 64 levels deep") {
		t.Errorf("last violation = %q, want it to say the walk stopped at its depth limit", last)
	}
}

// The walk asserts date-time, date, uuid and email wherever it reaches a
// string. It does not assert uri or any other format. Under anyOf or oneOf, a
// value is a violation only if every alternative that its structure fits
// refuses it.
func TestFormatViolations(t *testing.T) {
	t.Parallel()
	sch := compileFile(t, "testdata/format.schema.json")
	tests := []struct {
		name     string
		instance string
		want     []string
	}{
		{"valid values of each", `{"shipDate":"2025-01-02T03:04:05Z","birthday":"2025-01-02","id":"123e4567-e89b-12d3-a456-426614174000","email":"alice@example.com"}`, nil},
		{"a date-time with an offset, a fraction and lower case", `{"shipDate":"2025-01-02t03:04:05.5+02:00"}`, nil},
		{"each format broken", `{"shipDate":"next week","birthday":"2025-1-2","id":"42","email":"Alice <alice@example.com>"}`, []string{
			`$.birthday: format: "2025-1-2" is not an RFC 3339 full-date such as 2025-01-01`,
			`$.email: format: "Alice <alice@example.com>" is not an email address such as user@example.com`,
			`$.id: format: "42" is not a UUID such as 123e4567-e89b-12d3-a456-426614174000`,
			`$.shipDate: format: "next week" is not an RFC 3339 date-time such as 2025-01-01T12:00:00Z`,
		}},
		{"a date is not a date-time, nor a date-time a date", `{"shipDate":"2025-01-02","birthday":"2025-01-02T00:00:00Z"}`, []string{"$.birthday", "$.shipDate"}},
		{"an impossible day", `{"birthday":"2025-02-30"}`, []string{"$.birthday"}},
		{"uri is not asserted", `{"home":"/relative/{id}"}`, nil},
		{"through items and a $ref", `{"lines":[{"at":"2025-01-02T00:00:00Z"},{"at":"soon"}]}`, []string{"$.lines[1].at"}},
		{"through additionalProperties", `{"extra":{"a":"2025-01-02","b":"tomorrow"}}`, []string{"$.extra.b"}},
		{"through allOf", `{"due":"later"}`, []string{"$.due"}},
		{"anyOf: one fitting alternative holds", `{"when":"2025-01-02T00:00:00Z"}`, nil},
		{"anyOf: null fits another alternative", `{"when":null}`, nil},
		{"anyOf: every fitting alternative refuses it", `{"when":"someday"}`, []string{"$.when"}},
		{"oneOf: a value of the other alternative's type", `{"maybe":7}`, nil},
		{"oneOf: a string that is no uuid", `{"maybe":"x"}`, []string{"$.maybe"}},
		{"a value of another type is the structural walk's, reported once", `{"shipDate":7}`, []string{"$.shipDate"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sch.Violations(decode(t, tt.instance))
			if len(tt.want) > 0 && strings.Contains(tt.want[0], ": ") {
				sort.Strings(got)
				if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
					t.Fatalf("Violations =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
				}
				return
			}
			if gotPaths := paths(got); strings.Join(gotPaths, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("Violations = %q, want at %q", got, tt.want)
			}
		})
	}
}

// The violation that is reported must not depend on the order in which Go
// ranges over a map. The library stops at the first failing property of a node.
// A node with several failing properties has no first one. So the walk takes
// apart every node that combines subschemas and reports what is wrong in each
// part. Each instance below breaks several properties under an allOf, an anyOf
// and a oneOf. The report must be the same bytes over many runs. A failure that
// the library chose among nine would repeat 50 times only by luck.
func TestViolationsAreTheSameEveryRun(t *testing.T) {
	t.Parallel()
	const runs = 50
	bad := `"a":1,"b":2,"c":3,"d":4,"e":5,"f":"x","g":"x","h":"x","i":"x"`
	tests := []struct {
		name     string
		instance string
	}{
		{"several properties wrong in each part", `{` + bad + `,"either":{` + bad + `},"exactlyOne":{` + bad + `}}`},
		{"a oneOf that two parts accept", `{"exactlyOne":{}}`},
	}
	sch := compileFile(t, manySchema)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instance := decode(t, tt.instance)
			first := strings.Join(sch.Violations(instance), "\n")
			if first == "" {
				t.Fatal("no violations for an instance that breaks its schema")
			}
			for i := 1; i < runs; i++ {
				if got := strings.Join(sch.Violations(instance), "\n"); got != first {
					t.Fatalf("run %d reports\n%s\nrun 0 reported\n%s", i, got, first)
				}
			}
		})
	}
}

// TestAcceptsIsTheStructure holds Accepts to the answer that Violations gives.
// The exception is a format that a string breaks, which Accepts does not assert.
func TestAcceptsIsTheStructure(t *testing.T) {
	t.Parallel()
	sch, err := CompileValue(map[string]any{
		"type":       "object",
		"required":   []any{"id"},
		"properties": map[string]any{"id": map[string]any{"type": "string"}, "at": map[string]any{"type": "string", "format": "date-time"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		v    any
		want bool
	}{
		{map[string]any{"id": "a"}, true},
		{map[string]any{"id": 7}, false},
		{map[string]any{}, false},
		{map[string]any{"id": "a", "at": "2026-11-14T10:00:00Z"}, true},
		{map[string]any{"id": "a", "at": "next week"}, true},
	}
	for _, tt := range tests {
		if got := sch.Accepts(tt.v); got != tt.want {
			t.Errorf("Accepts(%v) = %v, want %v", tt.v, got, tt.want)
		}
	}
}
