package openapi

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
	"github.com/ph-s/liar/internal/testutil"
)

var update = flag.Bool("update", false, "rewrite testdata/openapi/*/want from what Generate writes now, and testdata/openapi/lib/*.json from what the libraries evaluate to")

var fixtures = testutil.RootPath("testdata/openapi")

// specFile returns the one openapi.* file in a fixture folder.
func specFile(t *testing.T, dir string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "openapi.*"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("%s: want one openapi.* file, got %v (%v)", dir, matches, err)
	}
	return matches[0]
}

func generateFixture(t *testing.T, path string, opts Options) *Result {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	opts.Source = filepath.Base(path)
	res, err := Generate(spec, opts)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return res
}

// TestGenerateGolden holds every file that Generate writes for each fixture spec to the tree
// in the fixture's want/ folder. Run it with -update to accept a change, then read the diff.
func TestGenerateGolden(t *testing.T) {
	tests := []struct {
		name         string
		wantWarnings []string
	}{
		{name: "petstore3"},
		{name: "features30", wantWarnings: []string{`skipped path /shelves/{name}.json: segment "{name}.json" mixes a parameter with text`}},
		{name: "features31"},
		{name: "features32", wantWarnings: []string{"skipped GET /books/{isbn}: additionalOperations names GET, which the path's get field declares"}},
		{name: "shop"},
		{name: "keywords", wantWarnings: []string{"servers: the servers do not share one path; every path is served under /v1"}},
		{name: "stateful-lists"},
		{name: "stateful-items"},
		{name: "stateful-keys"},
		{name: "stateful-paths"},
		{name: "stateful-creates"},
		{name: "stateful-updates"},
		{name: "stateful-deletes"},
		{name: "stateful-schemas"},
		{name: "stateful-pages"},
		{name: "stateful-hatches"},
		{name: "stateful-nested"},
		{name: "stateful-number-keys"},
		{name: "orders"},
		{name: "stateful-sorts"},
		{name: "todo-params"},
		{name: "todo-statuses"},
		{name: "references"},
		{name: "linked-lists"},
		{name: "stateful-refused-defaults"},
		{name: "callback-item-schema"},
		{name: "errors-shared"},
		{name: "errors-default"},
		{name: "callbacks", wantWarnings: []string{"POST /jobs/{jobId}/run: callback status skipped: {$request.query.notify}/status/{$statusCode} uses $statusCode"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(fixtures, tt.name)
			res := generateFixture(t, specFile(t, dir), Options{})

			if len(res.Warnings) != len(tt.wantWarnings) {
				t.Errorf("warnings = %q, want %d like %q", res.Warnings, len(tt.wantWarnings), tt.wantWarnings)
			}
			for i, w := range tt.wantWarnings {
				if i < len(res.Warnings) && !strings.HasPrefix(res.Warnings[i].String(), w) {
					t.Errorf("warning %d = %q, want it to start %q", i, res.Warnings[i], w)
				}
			}

			wantDir := filepath.Join(dir, "want")
			if *update {
				if err := os.RemoveAll(wantDir); err != nil {
					t.Fatal(err)
				}
				for p, b := range res.Files {
					target := filepath.Join(wantDir, filepath.FromSlash(p))
					if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(target, b, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			want := testutil.ReadTree(t, wantDir)
			for _, p := range slices.Sorted(maps.Keys(want)) {
				got, ok := res.Files[p]
				if !ok {
					t.Errorf("%s is not written", p)
				} else if !bytes.Equal(got, want[p]) {
					t.Errorf("%s differs from want/%s (run go test -update and read the diff):\n%s", p, p, got)
				}
			}
			for _, p := range slices.Sorted(maps.Keys(res.Files)) {
				if _, ok := want[p]; !ok {
					t.Errorf("%s is written but not in want/", p)
				}
			}
		})
	}
}

func TestParseRefuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file    string
		wantErr string
	}{
		{"swagger2.yaml", "Swagger 2, which liar import does not read"},
		{"remote-ref.yaml", `#/paths/~1a/get/responses/200/content/application~1json/schema: $ref "https://example.com/schemas.yaml#/Thing" points outside this file`},
		{"dangling-ref.yaml", `$ref "#/components/schemas/Missing": nothing at "components"`},
		{"percent-encoded-slash.yaml", `#/paths/~1a/get/responses/200/content/application~1json/schema: $ref "#/components/schemas/a%2Fb": nothing at "a"`},
		{"malformed.yaml", "reading YAML:"},
		{"malformed.json", "reading JSON: invalid character '}'"},
		{"two-documents.yaml", "more than one YAML document"},
		{"no-version.yaml", "it has no openapi version"},
		{"version-4.yaml", "openapi 4.0.0 is not a version liar import reads"},
		{"not-an-object.yaml", "the top level is not an object"},
		{"empty.yaml", "the file is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(fixtures, "errors", tt.file))
			if err != nil {
				t.Fatal(err)
			}
			_, err = Parse(data)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Parse error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// injected is the code that testdata/openapi/injection puts after a line break in every
// string the spec gives. Read as Jsonnet, it adds a route that answers 'INJECTED'.
const injected = "PUT: { body: 'INJECTED' }"

// TestImportKeepsSpecTextOutOfCode imports a spec that carries a line break and then code in
// every string and name the import reads, the file it is saved as and the URL it came from. A
// file the import writes holds that text only in a comment or a string, and the mock serves
// exactly the spec's operations.
func TestImportKeepsSpecTextOutOfCode(t *testing.T) {
	t.Parallel()
	payload := "\n" + injected + ", #"
	data, err := os.ReadFile(specFile(t, filepath.Join(fixtures, "injection")))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	res, err := Generate(spec, Options{Source: "openapi.yaml" + payload, From: "http://h/openapi.yaml" + payload})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	dir := t.TempDir()
	for _, p := range slices.Sorted(maps.Keys(res.Files)) {
		for n, line := range strings.Split(string(res.Files[p]), "\n") {
			for at := 0; ; at++ {
				i := strings.Index(line[at:], injected)
				if i < 0 {
					break
				}
				at += i
				if inCode(line, at) {
					t.Errorf("%s:%d runs spec text as code: %s", p, n+1, line)
				}
			}
		}
		target := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, res.Files[p], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	vm, err := loader.NewVM(eval.Options{RouterPath: filepath.Join(dir, "liar.jsonnet")})
	if err != nil {
		t.Fatal(err)
	}
	table, err := loader.RouteTable(vm, 30*time.Second)
	if err != nil {
		t.Fatalf("the router does not load: %v", err)
	}
	var got []string
	for _, r := range table.Rows() {
		got = append(got, r.Method+" "+r.Pattern)
	}
	want := []string{"DELETE /pets/{id}", "GET /pets/{id}", "GET /pets", "POST /pets"}
	if !slices.Equal(got, want) {
		t.Errorf("routes = %q, want the spec's operations %q", got, want)
	}
}

// inCode reports whether the byte at of line is Jsonnet code: in no comment and in no string
// that the line opens. A generated file writes no string or comment over more than one line,
// so a line can be read on its own; were it to, this would call the text code and fail, not pass.
func inCode(line string, at int) bool {
	var quote byte
	for i := 0; i < at; i++ {
		c := line[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '#', c == '/' && strings.HasPrefix(line[i:], "//"):
			return false
		}
	}
	return quote == 0
}

func TestGenerateRefusesASpecWithNothingToServe(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(fixtures, "errors", "no-servable-path.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Generate(spec, Options{})
	if err == nil || !strings.Contains(err.Error(), "no operation liar can serve") || !strings.Contains(err.Error(), "skipped path /files/{name}.json") {
		t.Errorf("Generate error = %v, want it to say there is nothing to serve and why", err)
	}
}

func TestConvert30(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   map[string]any
		want map[string]any
	}{
		{
			name: "nullable becomes a type array",
			in:   map[string]any{"type": "string", "nullable": true},
			want: map[string]any{"type": []any{"string", "null"}},
		},
		{
			name: "nullable admits null to an enum",
			in:   map[string]any{"type": "string", "nullable": true, "enum": []any{"a"}},
			want: map[string]any{"type": []any{"string", "null"}, "enum": []any{"a", nil}},
		},
		{
			name: "nullable false is dropped",
			in:   map[string]any{"type": "string", "nullable": false},
			want: map[string]any{"type": "string"},
		},
		{
			name: "example becomes examples",
			in:   map[string]any{"type": "integer", "example": 3.0},
			want: map[string]any{"type": "integer", "examples": []any{3.0}},
		},
		{
			name: "boolean exclusive bounds become numbers",
			in:   map[string]any{"minimum": 0.0, "exclusiveMinimum": true, "maximum": 9.0, "exclusiveMaximum": false},
			want: map[string]any{"exclusiveMinimum": 0.0, "maximum": 9.0},
		},
		{
			name: "keywords that are not JSON Schema are dropped",
			in:   map[string]any{"type": "object", "discriminator": map[string]any{}, "xml": map[string]any{}, "externalDocs": map[string]any{}, "x-foo": 1.0},
			want: map[string]any{"type": "object"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := copyMap(tt.in)
			convert30(got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("convert30(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestLiarPattern(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path, want, wantWhy string
	}{
		{path: "/", want: "/"},
		{path: "/pets", want: "/pets"},
		{path: "/pets/", want: "/pets"},
		{path: "/pets/{petId}", want: "/pets/{petId}"},
		{path: "/pets/{pet-id}/photos/{9th}", want: "/pets/{pet_id}/photos/{_9th}"},
		{path: "/files/{name}.json", wantWhy: "mixes a parameter with text"},
		{path: "/a//b", wantWhy: "empty segment"},
		{path: "/a/{x-y}/{x_y}", wantWhy: "both {x_y}"},
		{path: "pets", wantWhy: "does not start with /"},
	}
	for _, tt := range tests {
		got, why := liarPattern(tt.path)
		if got != tt.want || !strings.Contains(why, tt.wantWhy) || (tt.wantWhy == "") != (why == "") {
			t.Errorf("liarPattern(%q) = %q, %q; want %q, %q", tt.path, got, why, tt.want, tt.wantWhy)
		}
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fn       func(string) string
		fnName   string
		in, want string
	}{
		{identifier, "identifier", "Pet", "Pet"},
		{identifier, "identifier", "pet.Status", "pet_Status"},
		{identifier, "identifier", "2fa", "_2fa"},
		{identifier, "identifier", "error", "errorModel"},
		{identifier, "identifier", "data", "dataModel"},
		{identifier, "identifier", "Ünïcode", "_n_code"},
		{fileStem, "fileStem", "pet.Status", "pet.Status"},
		{fileStem, "fileStem", "a/b c", "a_b_c"},
		{fileStem, "fileStem", "..", "_"},
		{resourceName, "resourceName", "Fleet Vehicles", "fleet-vehicles"},
		{resourceName, "resourceName", "  ", "root"},
		{resourceName, "resourceName", "user", "user"},
	}
	for _, tt := range tests {
		if got := tt.fn(tt.in); got != tt.want {
			t.Errorf("%s(%q) = %q, want %q", tt.fnName, tt.in, got, tt.want)
		}
	}
}

func TestNamerKeepsFileNamesDistinctAcrossCase(t *testing.T) {
	t.Parallel()
	n := newNamer(true)
	got := []string{n.unique("Pet"), n.unique("pet"), n.unique("PET")}
	want := []string{"Pet", "pet2", "PET3"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unique names = %v, want %v", got, want)
	}
}

// BenchmarkImport parses and generates a spec of about a megabyte, as JSON and as YAML.
func BenchmarkImport(b *testing.B) {
	doc := bigSpec(400)
	asJSON, err := json.Marshal(doc)
	if err != nil {
		b.Fatal(err)
	}
	var asYAML bytes.Buffer
	writeYAML(&asYAML, doc, 0)
	for _, tc := range []struct {
		name string
		data []byte
	}{{"json", asJSON}, {"yaml", asYAML.Bytes()}} {
		b.Run(fmt.Sprintf("%s-%dKiB", tc.name, len(tc.data)/1024), func(b *testing.B) {
			for b.Loop() {
				spec, err := Parse(tc.data)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := Generate(spec, Options{Source: "big"}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkImportRefChain imports a spec of n models, each referring to the one before it.
// Each model is the request body of a route of its own. Every route bundles the closure of its
// body's schema, so the chain is the case where the closures are largest.
func BenchmarkImportRefChain(b *testing.B) {
	data, err := json.Marshal(chainSpec(400))
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		spec, err := Parse(data)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := Generate(spec, Options{Source: "chain"}); err != nil {
			b.Fatal(err)
		}
	}
}

// chainSpec returns a spec of n models, Link0 to Link<n-1>. Each model has a field that holds
// the one before it, and a POST that takes one.
func chainSpec(n int) map[string]any {
	schemas, paths := map[string]any{}, map[string]any{}
	for i := range n {
		name := fmt.Sprintf("Link%d", i)
		props := map[string]any{"id": map[string]any{"type": "integer"}, "label": map[string]any{"type": "string"}}
		if i > 0 {
			props["prev"] = map[string]any{"$ref": fmt.Sprintf("#/components/schemas/Link%d", i-1)}
		}
		schemas[name] = map[string]any{"type": "object", "properties": props}
		content := map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/" + name}}}
		paths[fmt.Sprintf("/links%d", i)] = map[string]any{"post": map[string]any{
			"requestBody": map[string]any{"content": content},
			"responses":   map[string]any{"200": map[string]any{"description": "ok", "content": content}},
		}}
	}
	return map[string]any{
		"openapi":    "3.1.0",
		"info":       map[string]any{"title": "chain", "version": "1"},
		"paths":      paths,
		"components": map[string]any{"schemas": schemas},
	}
}

// bigSpec returns a spec of n resources. Each resource is a model with a dozen fields and a
// reference to one shared model, with a collection path and an item path that have the usual
// five operations.
func bigSpec(n int) map[string]any {
	schemas, paths := map[string]any{}, map[string]any{}
	ref := func(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }
	content := func(s any) map[string]any {
		return map[string]any{"application/json": map[string]any{"schema": s}}
	}
	for i := range n {
		name := fmt.Sprintf("Thing%d", i)
		props := map[string]any{"id": map[string]any{"type": "integer", "example": float64(i)}}
		for f := range 12 {
			props[fmt.Sprintf("field%d", f)] = map[string]any{"type": "string", "description": strings.Repeat("words ", 10)}
		}
		if i > 0 {
			props["owner"] = ref("Thing0")
		}
		schemas[name] = map[string]any{"type": "object", "required": []any{"id"}, "properties": props}
		ok := func(s any) map[string]any {
			return map[string]any{"200": map[string]any{"description": "ok", "content": content(s)}, "404": map[string]any{"description": "missing"}}
		}
		base := fmt.Sprintf("/things%d", i)
		paths[base] = map[string]any{
			"get":  map[string]any{"tags": []any{name}, "responses": ok(map[string]any{"type": "array", "items": ref(name)})},
			"post": map[string]any{"tags": []any{name}, "requestBody": map[string]any{"content": content(ref(name))}, "responses": ok(ref(name))},
		}
		paths[base+"/{id}"] = map[string]any{
			"get":    map[string]any{"responses": ok(ref(name))},
			"put":    map[string]any{"requestBody": map[string]any{"content": content(ref(name))}, "responses": ok(ref(name))},
			"delete": map[string]any{"responses": map[string]any{"204": map[string]any{"description": "gone"}}},
		}
	}
	return map[string]any{
		"openapi":    "3.0.3",
		"info":       map[string]any{"title": "big", "version": "1"},
		"paths":      paths,
		"components": map[string]any{"schemas": schemas},
	}
}

// writeYAML writes v in YAML's block style, the way people usually write a spec by hand.
// Scalars are written as JSON, which YAML reads as the same values.
func writeYAML(w *bytes.Buffer, v any, indent int) {
	pad := strings.Repeat("  ", indent)
	switch v := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			key, _ := json.Marshal(k)
			switch child := v[k].(type) {
			case map[string]any, []any:
				fmt.Fprintf(w, "%s%s:\n", pad, key)
				writeYAML(w, child, indent+1)
			default:
				val, _ := json.Marshal(child)
				fmt.Fprintf(w, "%s%s: %s\n", pad, key, val)
			}
		}
	case []any:
		for _, e := range v {
			val, _ := json.Marshal(e)
			fmt.Fprintf(w, "%s- %s\n", pad, val)
		}
	}
}

func TestKeyField(t *testing.T) {
	t.Parallel()
	props := func(names ...string) map[string]any {
		m := map[string]any{}
		for _, n := range names {
			m[n] = map[string]any{}
		}
		return m
	}
	tests := []struct {
		props        map[string]any
		param, model string
		want         string
	}{
		{props("id", "name"), "id", "Pet", "id"},
		{props("id", "username"), "username", "User", "username"},
		{props("id", "name"), "petId", "Pet", "id"},
		{props("id"), "book-id", "Book", "id"},
		{props("orderNumber"), "orderNumber", "Order", "orderNumber"},
		{props("Number"), "orderNumber", "Order", "Number"},
		{props("id"), "ownerId", "Pet", ""},
		{props("name"), "petId", "Pet", ""},
		{props("id"), "slug", "Post", ""},
	}
	for _, tt := range tests {
		if got := keyField(tt.props, tt.param, tt.model); got != tt.want {
			t.Errorf("keyField(%v, %q, %q) = %q, want %q", slices.Sorted(maps.Keys(tt.props)), tt.param, tt.model, got, tt.want)
		}
	}
}
