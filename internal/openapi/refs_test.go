package openapi

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func parseFixture(t *testing.T, name string) *Spec {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse %s: %v", name, err)
	}
	return spec
}

// TestLookupFollowsRFC6901 checks that lookup reads a reference as RFC 6901 §6 says. The
// fragment is percent-decoded first, so %2F separates two tokens. A "/" or "~" inside a key
// is written ~1 or ~0.
func TestLookupFollowsRFC6901(t *testing.T) {
	t.Parallel()
	spec := parseFixture(t, "refs/rfc6901.yaml")
	tests := []struct {
		ref       string
		wantTitle string // the title of the schema that the reference reaches
		wantErr   string
	}{
		{ref: "#/components/schemas/a~1b", wantTitle: "a/b"},
		{ref: "#/components/schemas/c~0d", wantTitle: "c~d"},
		{ref: "#/components/schemas/e~01f", wantTitle: "e~1f"},
		{ref: "#/components/schemas/Nested%2Fproperties%2Fcode", wantTitle: "code"},
		{ref: "#%2Fcomponents%2Fschemas%2Fa~1b", wantTitle: "a/b"},
		{ref: "#/components/schemas/Caf%C3%A9", wantTitle: "Café"},
		{ref: "#/components/schemas/Café", wantTitle: "Café"},
		{ref: "#/components/schemas/Both/allOf/1", wantTitle: "second"},
		{ref: "#/components/schemas/a%2Fb", wantErr: `nothing at "a"`},
		{ref: "#/components/schemas/a%7E1b", wantTitle: "a/b"},
		{ref: "#/components/schemas/a~2b", wantErr: `"a~2b" is not a JSON pointer token`},
		{ref: "#/components/schemas/a~", wantErr: `"a~" is not a JSON pointer token`},
		{ref: "#/components/schemas/Both/allOf/01", wantErr: `no element "01"`},
		{ref: "#/components/schemas/Both/allOf/-", wantErr: `no element "-"`},
		{ref: "#/components/schemas/Both/allOf/+1", wantErr: `no element "+1"`},
		{ref: "#/components/schemas/a%zzb", wantErr: "not percent-encoded UTF-8"},
		{ref: "#/components/schemas/Caf%E9", wantErr: "not percent-encoded UTF-8"},
		{ref: "#components", wantErr: "is not a JSON pointer"},
	}
	for _, tt := range tests {
		got, err := spec.lookup(tt.ref)
		switch {
		case tt.wantErr != "":
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), tt.ref) {
				t.Errorf("lookup(%q) error = %v, want one naming the $ref and containing %q", tt.ref, err, tt.wantErr)
			}
		case err != nil:
			t.Errorf("lookup(%q): %v", tt.ref, err)
		case obj(got)["title"] != tt.wantTitle:
			t.Errorf("lookup(%q) = %v, want the schema titled %q", tt.ref, got, tt.wantTitle)
		}
	}
}

// TestComponentOfFollowsRFC6901 checks that componentOf reads a reference as lookup does. The
// model that it names and the pointer within that model then agree with where lookup goes.
func TestComponentOfFollowsRFC6901(t *testing.T) {
	t.Parallel()
	tests := []struct {
		ref, wantName, wantRest string
		wantOK                  bool
	}{
		{"#/components/schemas/Pet", "Pet", "", true},
		{"#/components/schemas/a~1b", "a/b", "", true},
		{"#/components/schemas/c~0d", "c~d", "", true},
		{"#/components/schemas/Nested%2Fproperties%2Fcode", "Nested", "/properties/code", true},
		{"#%2Fcomponents%2Fschemas%2FPet", "Pet", "", true},
		{"#/components/schemas/Caf%C3%A9", "Café", "", true},
		{"#/components/schemas/Pet/properties/a~1b", "Pet", "/properties/a~1b", true},
		{"#/components/responses/Pet", "", "", false},
		{"#/components/schemas", "", "", false},
		{"other.yaml#/components/schemas/Pet", "", "", false},
	}
	for _, tt := range tests {
		name, rest, ok := componentOf(tt.ref)
		if name != tt.wantName || rest != tt.wantRest || ok != tt.wantOK {
			t.Errorf("componentOf(%q) = %q, %q, %v; want %q, %q, %v", tt.ref, name, rest, ok, tt.wantName, tt.wantRest, tt.wantOK)
		}
	}
}

// TestGenerateFollowsRFC6901 checks that the mock is written from what each reference
// reaches. There is a model for each key, however the key is written. There is a schema file
// that points into Nested where %2F split the reference.
func TestGenerateFollowsRFC6901(t *testing.T) {
	t.Parallel()
	spec := parseFixture(t, "refs/rfc6901.yaml")
	res, err := Generate(spec, Options{Source: "rfc6901.yaml"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, p := range []string{"schema/a_b.json", "schema/c_d.json", "schema/e_1f.json", "schema/Caf_.json"} {
		if _, ok := res.Files[p]; !ok {
			t.Errorf("no %s among %v", p, slices.Sorted(maps.Keys(res.Files)))
		}
	}
	body := string(res.Files["schema/post_splitBody.json"])
	if !strings.Contains(body, `"$ref": "Nested.json#/properties/code"`) {
		t.Errorf("schema/post_splitBody.json does not point into Nested:\n%s", body)
	}
	route := string(res.Files["routes/split.jsonnet"])
	if !strings.Contains(route, "body: 'N1'") {
		t.Errorf("routes/split.jsonnet does not answer Nested's code:\n%s", route)
	}
}

// TestRefsInDataAreNotReferences checks that liar does not read for references what a keyword
// holds as data, wherever it sits. A property or a response that has the name of a keyword
// is still a schema or a response, and liar checks its references.
func TestRefsInDataAreNotReferences(t *testing.T) {
	t.Parallel()
	spec := parseFixture(t, "refs/data-keywords.yaml")
	res, err := Generate(spec, Options{Source: "data-keywords.yaml"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	thing := string(res.Files["schema/Thing.json"])
	for _, want := range []string{`"example": {`, `"https://example.com/not-a-reference"`, `"x-meta": {`, `"$ref": "Flag.json"`} {
		if !strings.Contains(thing, want) {
			t.Errorf("schema/Thing.json lacks %s:\n%s", want, thing)
		}
	}
	// Other is reached through the properties named example and default, which are schemas, so
	// it is bundled with Thing. Missing is never reached.
	if strings.Contains(strings.Join(slices.Sorted(maps.Keys(res.Files)), " "), "Missing") {
		t.Errorf("a $ref held as data was followed: %v", slices.Sorted(maps.Keys(res.Files)))
	}
}

func TestParseChecksRefsInPropertiesNamedLikeKeywords(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(fixtures, "errors", "data-keyword-lookalike-property.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Parse(data)
	if err == nil || !strings.Contains(err.Error(), `$ref "#/components/schemas/Missing"`) {
		t.Errorf("Parse error = %v, want the dangling $ref under a property named example", err)
	}
}

// TestParseRefusesARefCycle checks that Parse refuses a chain of references that returns to
// where it began. Such a chain has no end. Liar used to read it as a response with no content.
func TestParseRefusesARefCycle(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(fixtures, "errors", "ref-cycle.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Parse(data)
	want := `$ref cycle: #/components/responses/Second -> #/components/responses/First -> #/components/responses/Second`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Parse error = %v, want it to contain %q", err, want)
	}
}

// TestGenerateReportsARefCycleInsteadOfDroppingTheResponse checks that Generate does not
// take a cycle for "no content". This holds even for a spec that did not come through Parse
// and so was never checked.
func TestGenerateReportsARefCycleInsteadOfDroppingTheResponse(t *testing.T) {
	t.Parallel()
	spec := &Spec{root: map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]any{"title": "Loop", "version": "1"},
		"paths": map[string]any{"/a": map[string]any{"get": map[string]any{"responses": map[string]any{
			"200": map[string]any{"$ref": "#/components/responses/First"},
		}}}},
		"components": map[string]any{"responses": map[string]any{
			"First":  map[string]any{"$ref": "#/components/responses/Second"},
			"Second": map[string]any{"$ref": "#/components/responses/First"},
		}},
	}}
	_, err := Generate(spec, Options{Source: "loop.yaml"})
	if err == nil || !strings.Contains(err.Error(), "$ref cycle") {
		t.Errorf("Generate error = %v, want it to name the $ref cycle", err)
	}
}
