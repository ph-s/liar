package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/coverage"
	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/router"
	"github.com/ph-s/liar/internal/server"
	"github.com/ph-s/liar/internal/testutil"
)

var specs = testutil.RootPath("testdata/openapi")

func TestRunImport(t *testing.T) {
	t.Parallel()
	petstore, err := filepath.Abs(filepath.Join(specs, "petstore3", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	features30, err := filepath.Abs(filepath.Join(specs, "features30", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	requestExamples, err := filepath.Abs(filepath.Join(specs, "request-examples", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		before     map[string]string
		args       []string
		runs       int // how many times to run it; 0 means once
		wantCode   int
		wantOut    []string
		wantStderr []string
		// Each file in wantFiles must exist afterwards with this content. "" means that the file
		// only has to exist.
		wantFiles map[string]string
		// wantAbsent must not exist afterwards.
		wantAbsent []string
	}{
		{
			name:      "a spec writes the mock and names each file",
			args:      []string{petstore},
			wantOut:   []string{"liar.jsonnet\n", filepath.Join("routes", "pet.jsonnet") + "\n", filepath.Join("schema", "Pet.json") + "\n"},
			wantFiles: map[string]string{"liar.jsonnet": "", "model/Pet.libsonnet": "", "lib/check.libsonnet": ""},
		},
		{
			name:      "a folder with unrelated files is fine",
			before:    map[string]string{"README.md": "mine", "routes/other.jsonnet": "{}"},
			args:      []string{petstore},
			wantFiles: map[string]string{"README.md": "mine", "routes/other.jsonnet": "{}", "routes/pet.jsonnet": ""},
		},
		{
			name:       "importing again refuses, names the files and keeps the edits",
			args:       []string{petstore},
			runs:       2,
			before:     map[string]string{"model/Pet.libsonnet": "// edited by hand\n{ new(fields={}, seed=0):: fields }\n"},
			wantCode:   1,
			wantStderr: []string{"nothing was written", "  " + filepath.Join("model", "Pet.libsonnet") + "\n"},
			wantFiles:  map[string]string{"model/Pet.libsonnet": "// edited by hand\n{ new(fields={}, seed=0):: fields }\n"},
			wantAbsent: []string{"liar.jsonnet", "routes/pet.jsonnet"},
		},
		{
			name:       "importing twice names the tests as well as the mock",
			args:       []string{petstore},
			runs:       2,
			wantCode:   1,
			wantStderr: []string{"nothing was written", "  " + filepath.Join("model", "Pet.libsonnet") + "\n", "  " + filepath.Join("tests", "pet.seed.json") + "\n", "  " + filepath.Join("tests", "user.seed.json") + "\n"},
		},
		{
			name:       "a seed test in the folder refuses everything and is named",
			before:     map[string]string{"tests/pet.seed.json": "mine\n"},
			args:       []string{petstore},
			wantCode:   1,
			wantStderr: []string{"nothing was written", "  " + filepath.Join("tests", "pet.seed.json") + "\n", "run liar import again with --overwrite"},
			wantFiles:  map[string]string{"tests/pet.seed.json": "mine\n"},
			wantAbsent: []string{"liar.jsonnet", "routes/pet.jsonnet", "tests/store.seed.json"},
		},
		{
			name:       "an example test in the folder refuses everything and is named",
			before:     map[string]string{"tests/notes.example.json": "mine\n"},
			args:       []string{requestExamples},
			wantCode:   1,
			wantStderr: []string{"nothing was written", "  " + filepath.Join("tests", "notes.example.json") + "\n", "run liar import again with --overwrite"},
			wantFiles:  map[string]string{"tests/notes.example.json": "mine\n"},
			wantAbsent: []string{"liar.jsonnet", "tests/notes.seed.json"},
		},
		{
			name:       "a path liar cannot serve is named and the rest is written",
			args:       []string{features30},
			wantStderr: []string{"liar import: skipped path /shelves/{name}.json", "1 thing left out"},
			wantFiles:  map[string]string{"routes/books.jsonnet": "", "data/Book.json": "", "lib/errors.jsonnet": ""},
		},
		{
			name:       "no spec is a usage error",
			wantCode:   2,
			wantStderr: []string{"liar import: takes one spec, a file or an http or https URL, and at most one folder, got 0 arguments"},
		},
		{
			name:       "three arguments are a usage error",
			args:       []string{petstore, "a", "b"},
			wantCode:   2,
			wantStderr: []string{"and at most one folder, got 3 arguments"},
		},
		{
			name:       "a folder after the spec is created and written into",
			args:       []string{petstore, "mocks/pets"},
			wantOut:    []string{"liar.jsonnet\n"},
			wantFiles:  map[string]string{"mocks/pets/liar.jsonnet": "", "mocks/pets/routes/pet.jsonnet": ""},
			wantAbsent: []string{"liar.jsonnet"},
		},
		{
			name:       "--dry-run names the files and writes nothing",
			args:       []string{"--dry-run", petstore, "mock"},
			wantOut:    []string{"liar.jsonnet\n", filepath.Join("routes", "pet.jsonnet") + "\n"},
			wantStderr: []string{"liar import: stateful Pet", "liar import: tests/ is not listed"},
			wantAbsent: []string{"mock", "liar.jsonnet"},
		},
		{
			name:       "an unknown flag is a usage error",
			args:       []string{"--nope", petstore},
			wantCode:   2,
			wantStderr: []string{"liar import: unknown flag: --nope"},
		},
		{
			name:       "a missing spec is the input's fault",
			args:       []string{"missing.yaml"},
			wantCode:   3,
			wantStderr: []string{"liar import: open missing.yaml"},
			wantAbsent: []string{"liar.jsonnet"},
		},
		{
			name:       "a spec liar cannot read writes nothing",
			args:       []string{filepath.Join(must(filepath.Abs(specs)), "errors", "swagger2.yaml")},
			wantCode:   3,
			wantAbsent: []string{"liar.jsonnet", "lib/check.libsonnet"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for p, content := range tt.before {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), content)
			}
			var stdout, stderr string
			var code int
			for i := range max(tt.runs, 1) {
				stdout, stderr, code = runIn(t, dir, append([]string{"import"}, tt.args...)...)
				// In a refusal case, the first run imports over the before files and
				// refuses. The loop then writes the before files again before the
				// second run.
				if tt.runs > 1 && i == 0 {
					for p, content := range tt.before {
						testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), content)
					}
					if code != 0 && code != 1 {
						t.Fatalf("first run: exit %d\n%s", code, stderr)
					}
				}
			}
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\nstderr:\n%s", code, tt.wantCode, stderr)
			}
			for _, w := range tt.wantOut {
				if !strings.Contains(stdout, w) {
					t.Errorf("stdout lacks %q:\n%s", w, stdout)
				}
			}
			for _, w := range tt.wantStderr {
				if !strings.Contains(stderr, w) {
					t.Errorf("stderr lacks %q:\n%s", w, stderr)
				}
			}
			for p, want := range tt.wantFiles {
				b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
				if err != nil {
					t.Errorf("%s: %v", p, err)
				} else if want != "" && string(b) != want {
					t.Errorf("%s holds %q, want %q", p, b, want)
				}
			}
			for _, p := range tt.wantAbsent {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err == nil {
					t.Errorf("%s exists, want it not written", p)
				}
			}
		})
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// TestRunImportStatelessFlag checks that --stateless keeps every resource stateless. The import
// says so instead of printing the report, and the router declares no store. Without the flag,
// the import prints the report, with a line for each stateful resource and each stateless
// operation. The header of the router holds the same lines.
func TestRunImportStatelessFlag(t *testing.T) {
	t.Parallel()
	spec := filepath.Join(specs, "petstore3", "openapi.yaml")
	for _, tc := range []struct {
		args       []string
		wantStderr []string
		wantRouter []string
		lacks      []string
	}{
		{
			args:       []string{spec},
			wantStderr: []string{"liar import: stateful Pet at /pet and /pet/{petId}, keyed by id", "liar import: stateless GET /user/login: it is on no resource's paths"},
			wantRouter: []string{"store:: {"},
			lacks:      []string{"Imported with --stateless", "//   stateful Pet"},
		},
		{
			args:       []string{"--stateless", spec},
			wantStderr: []string{"liar import: stateful import is off (--stateless): no operation keeps what a client writes"},
			wantRouter: []string{"// Imported with --stateless: no operation keeps what a client writes."},
			lacks:      []string{"store:: {", "stateful Pet"},
		},
	} {
		dir := t.TempDir()
		_, stderr, code := runIn(t, dir, append([]string{"import"}, tc.args...)...)
		if code != 0 {
			t.Fatalf("%v: exit %d\n%s", tc.args, code, stderr)
		}
		for _, w := range tc.wantStderr {
			if !strings.Contains(stderr, w) {
				t.Errorf("%v: stderr lacks %q:\n%s", tc.args, w, stderr)
			}
		}
		b, err := os.ReadFile(filepath.Join(dir, "liar.jsonnet"))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range tc.wantRouter {
			if !strings.Contains(string(b), w) {
				t.Errorf("%v: liar.jsonnet lacks %q:\n%s", tc.args, w, b)
			}
		}
		for _, w := range tc.lacks {
			if strings.Contains(string(b), w) || strings.Contains(stderr, w) {
				t.Errorf("%v: has %q", tc.args, w)
			}
		}
		stateless := tc.args[0] == "--stateless"
		if routes, err := os.ReadFile(filepath.Join(dir, "routes", "pet.jsonnet")); err != nil || stateless && strings.Contains(string(routes), "liar/store.libsonnet") {
			t.Errorf("%v: routes/pet.jsonnet reads the store under --stateless (%v)", tc.args, err)
		}
		// The header of the router says whether the mock is stateless, so liar test --coverage
		// lists the spec as the mock serves it.
		if _, got, err := checkSpec("", filepath.Join(dir, "liar.jsonnet"), dir); err != nil || got != stateless {
			t.Errorf("%v: liar test --coverage reads the mock as stateless %v (%v), want %v", tc.args, got, err, stateless)
		}
	}
}

// importAndServe imports a fixture spec into a fresh folder and serves it in the test process.
// The returned buffer collects the log of the server, including std.trace output.
func importAndServe(t *testing.T, fixture string, violations bool) (*server.Server, *bytes.Buffer) {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(specs, fixture, "openapi.*"))
	if len(matches) != 1 {
		t.Fatalf("%s: want one openapi.* file, got %v", fixture, matches)
	}
	dir := t.TempDir()
	if _, stderr, code := runIn(t, dir, "import", matches[0]); code != 0 {
		t.Fatalf("liar import %s: exit %d\n%s", matches[0], code, stderr)
	}
	if violations {
		// This is what a user does to see the violations: set showViolations in the table of
		// each operation, beside its responses.
		files, _ := filepath.Glob(filepath.Join(dir, "routes", "*.jsonnet"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			testutil.WriteFile(t, f, strings.ReplaceAll(string(b), "responses: responses,", "responses: responses,\nshowViolations: true,"))
		}
	}
	log := &bytes.Buffer{}
	srv := server.New(server.Options{
		Eval:   eval.Options{RouterPath: filepath.Join(dir, "liar.jsonnet")},
		Log:    server.LogVerbose,
		ErrOut: log,
	})
	if err := srv.LoadError(); err != nil {
		t.Fatalf("serving the imported %s: %v", fixture, err)
	}
	return srv, log
}

// TestImportedMocksAnswer serves each imported fixture and checks that its answers match what
// the spec declares.
func TestImportedMocksAnswer(t *testing.T) {
	t.Parallel()
	const pet = `{"category":{"id":1,"name":"Dogs"},"id":10,"name":"doggie","photoUrls":["photoUrls-672"],"status":"sold","tags":[{"id":175,"name":"name-890"}]}`
	const dune = `{"format":"paperback","id":1,"isbn":"00000000-0000-4000-8000-000000780671","published":"2025-01-10","subtitle":"subtitle-586","tags":[],"title":"Dune"}`
	const rex = `{"category":{"id":1,"name":"Dogs"},"id":11,"name":"rex","photoUrls":[],"status":"sold","tags":[{"id":175,"name":"name-890"}]}`
	const emma = `{"format":"paperback","id":2,"isbn":"00000000-0000-4000-8000-000000780671","published":"2025-01-10","subtitle":null,"tags":[],"title":"Emma"}`
	json := map[string]string{"Content-Type": "application/json"}
	tests := []struct {
		name       string
		fixture    string
		violations bool
		method     string
		target     string
		headers    map[string]string
		body       string
		wantStatus int
		// wantBody is the exact body. It is compared as JSON when both parse. "-" means an empty
		// body.
		wantBody     string
		wantContains []string
		wantLacks    []string
		wantType     string
		wantHeaders  map[string]string
		wantTrace    string
		// wantLines is the number of non-empty lines in a streamed body. It applies where it is
		// set.
		wantLines int
	}{
		// Swagger Petstore: data/Pet.json starts as one record built from the field examples,
		// and the model adds the rest.
		{name: "a lookup answers the record, through its model", fixture: "petstore3", method: "GET", target: "/pet/10", wantStatus: 200, wantBody: pet},
		{name: "an id with no record is the spec's 404", fixture: "petstore3", method: "GET", target: "/pet/7", wantStatus: 404, wantBody: "-"},
		{name: "a lookup by a field named like the parameter", fixture: "petstore3", method: "GET", target: "/user/theUser", wantStatus: 200, wantContains: []string{`"username":"theUser"`, `"id":10`}},
		{name: "a lookup by a parameter named for its model", fixture: "petstore3", method: "GET", target: "/store/order/10", wantStatus: 200, wantContains: []string{`"petId":10`}},
		{name: "an array parameter filters by any of its values, an object item by any field", fixture: "petstore3", method: "GET", target: "/pet/findByTags?tags=a&tags=name-890", wantStatus: 200, wantBody: "[" + pet + "]"},
		{name: "an array parameter that matches no item is an empty list", fixture: "petstore3", method: "GET", target: "/pet/findByTags?tags=a", wantStatus: 200, wantBody: "[]"},
		{name: "a required query parameter left out is the spec's 400", fixture: "petstore3", method: "GET", target: "/pet/findByStatus", wantStatus: 400, wantBody: "-",
			wantTrace: "the request parameters break their schemas: query parameter status is required"},
		{name: "a query parameter outside its enum is refused", fixture: "petstore3", violations: true, method: "GET", target: "/pet/findByStatus?status=lost", wantStatus: 400,
			wantContains: []string{`"detail":"the request parameters do not match their schemas"`, `query parameter status: enum`}},
		{name: "a path parameter of the wrong type is the spec's 404", fixture: "petstore3", method: "GET", target: "/pet/abc", wantStatus: 404, wantBody: "-"},
		{name: "and a bare 404 where it declares none, as for a missing pet", fixture: "petstore3", method: "DELETE", target: "/pet/abc", wantStatus: 404, wantBody: "-"},
		{name: "a body's date-time that is not one is refused, as the API would", fixture: "petstore3", violations: true, method: "POST", target: "/store/order",
			headers: map[string]string{"Content-Type": "application/json"}, body: `{"id":5,"petId":10,"shipDate":"next week"}`, wantStatus: 400,
			wantContains: []string{`$.shipDate: format: \"next week\" is not an RFC 3339 date-time`}},
		{name: "and one that is one is taken", fixture: "petstore3", method: "POST", target: "/store/order",
			headers: map[string]string{"Content-Type": "application/json"}, body: `{"id":5,"petId":10,"shipDate":"2025-01-02T03:04:05Z"}`, wantStatus: 200},
		{name: "a declared response header is answered", fixture: "petstore3", method: "GET", target: "/user/login", wantStatus: 200,
			wantHeaders: map[string]string{"X-Rate-Limit": "762", "X-Expires-After": "2025-01-06T12:00:00Z"}},
		{name: "a list filters by a query parameter named like a field", fixture: "petstore3", method: "GET", target: "/pet/findByStatus?status=sold", wantStatus: 200, wantBody: "[" + pet + "]"},
		{name: "a filter that matches nothing is an empty list", fixture: "petstore3", method: "GET", target: "/pet/findByStatus?status=available", wantStatus: 200, wantBody: "[]"},
		{name: "a create stores its body under the next id, and answers it over the model's defaults", fixture: "petstore3", method: "POST", target: "/pet", headers: json,
			body: `{"name":"rex","photoUrls":[]}`, wantStatus: 200, wantBody: rex},
		{name: "what a create stored is read back", fixture: "petstore3", method: "GET", target: "/pet/11", wantStatus: 200, wantBody: rex},
		{name: "a replace by the id in the body", fixture: "petstore3", method: "PUT", target: "/pet", headers: json,
			body: `{"id":11,"name":"max","photoUrls":[],"status":"available"}`, wantStatus: 200, wantContains: []string{`"id":11`, `"name":"max"`}},
		{name: "a list reads the store as it is now", fixture: "petstore3", method: "GET", target: "/pet/findByStatus?status=available", wantStatus: 200, wantContains: []string{`"name":"max"`}},
		{name: "a replace of an id with no record is the spec's 404", fixture: "petstore3", method: "PUT", target: "/pet", headers: json,
			body: `{"id":99,"name":"max","photoUrls":[]}`, wantStatus: 404, wantBody: "-"},
		{name: "a replace whose body names no id answers as before, and writes nothing", fixture: "petstore3", method: "PUT", target: "/pet", headers: json,
			body: `{"name":"max","photoUrls":[]}`, wantStatus: 200, wantContains: []string{`"id":10`, `"name":"max"`}},
		{name: "a delete removes the record", fixture: "petstore3", method: "DELETE", target: "/pet/11", wantStatus: 200, wantBody: "-"},
		{name: "a deleted record is gone", fixture: "petstore3", method: "GET", target: "/pet/11", wantStatus: 404, wantBody: "-"},
		{name: "a delete of an id with no record is a 404", fixture: "petstore3", method: "DELETE", target: "/pet/11", wantStatus: 404, wantBody: "-"},
		{name: "a body that breaks its schema gets the spec's 400, and the violations are traced", fixture: "petstore3", method: "POST", target: "/pet", headers: json,
			body: `{"name":1}`, wantStatus: 400, wantBody: "-",
			wantTrace: `the request body breaks its schema: $: required: missing properties: ["photoUrls"]; $.name: type: 1 has type "integer", want "string"`},
		{name: "showViolations sends them instead", fixture: "petstore3", violations: true, method: "POST", target: "/pet", headers: json,
			body: `{"name":1}`, wantStatus: 400,
			wantBody: `{"detail":"the request body does not match its schema","status":400,"title":"Bad Request","type":"about:blank","violations":["$: required: missing properties: [\"photoUrls\"]","$.name: type: 1 has type \"integer\", want \"string\""]}`},
		{name: "a missing required body is refused", fixture: "petstore3", method: "PUT", target: "/pet", wantStatus: 400},
		{name: "a form body is accepted unchecked where the spec allows one", fixture: "petstore3", method: "POST", target: "/pet",
			headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, body: "name=rex", wantStatus: 200,
			// The id is 12, not 11. An earlier case deleted 11, and liar never makes a deleted id
			// again.
			wantBody: `{"category":{"id":1,"name":"Dogs"},"id":12,"name":"doggie","photoUrls":["photoUrls-672"],"status":"sold","tags":[{"id":175,"name":"name-890"}]}`},
		{name: "a body that refers to another model's schema is checked through it", fixture: "petstore3", method: "POST", target: "/user/createWithList", headers: json,
			body: `[{"id":1}]`, wantStatus: 200, wantContains: []string{`"username":"theUser"`}},
		{name: "with no 4xx declared, a bad body gets a bare 400", fixture: "petstore3", method: "POST", target: "/user/createWithList", headers: json,
			body: `[{"id":"x"}]`, wantStatus: 400, wantBody: "-"},
		{name: "a body that refers to another model's schema is refused through it", fixture: "petstore3", violations: true, method: "POST", target: "/user/createWithList", headers: json,
			body: `[{"id":"x"}]`, wantStatus: 400, wantContains: []string{`$[0].id: type: x has type \"string\", want \"integer\"`}},
		{name: "Prefer picks a declared status", fixture: "petstore3", method: "GET", target: "/pet/7", headers: map[string]string{"Prefer": "code=404"}, wantStatus: 404, wantBody: "-"},
		{name: "Prefer reads code among other preferences", fixture: "petstore3", method: "GET", target: "/pet/7", headers: map[string]string{"Prefer": "return=minimal, code=400"}, wantStatus: 400},
		{name: "Prefer wins over the body check", fixture: "petstore3", method: "POST", target: "/pet", headers: map[string]string{"Prefer": "code=422", "Content-Type": "application/json"}, body: `{}`, wantStatus: 422},
		{name: "the default response answers any other status", fixture: "petstore3", method: "GET", target: "/pet/7", headers: map[string]string{"Prefer": "code=503"}, wantStatus: 503, wantBody: "-"},
		{name: "a string response", fixture: "petstore3", method: "GET", target: "/user/login", wantStatus: 200, wantBody: `"string-917"`},
		{name: "a response with no content", fixture: "petstore3", method: "DELETE", target: "/store/order/1", wantStatus: 200, wantBody: "-"},

		// 3.0 features: examples, the shared error shape, ranges, cycles.
		{name: "a media example, through the model", fixture: "features30", method: "GET", target: "/books", wantStatus: 200, wantBody: "[" + dune + "," + emma + "]"},
		{name: "the examples of two operations are one set of records", fixture: "features30", method: "GET", target: "/books/1", wantStatus: 200, wantBody: dune},
		{name: "a lookup through a 2XX and a dashed parameter", fixture: "features30", method: "GET", target: "/books/2", wantStatus: 200, wantBody: emma},
		{name: "an id with no record is the spec's 404 in its shape", fixture: "features30", method: "GET", target: "/books/3", wantStatus: 404, wantBody: `{"code":7,"message":"it went wrong"}`},
		{name: "a shared error shape", fixture: "features30", method: "GET", target: "/books/3", headers: map[string]string{"Prefer": "code=404"}, wantStatus: 404, wantBody: `{"code":7,"message":"it went wrong"}`},
		{name: "an undeclared status says what is declared", fixture: "features30", method: "GET", target: "/books", headers: map[string]string{"Prefer": "code=418"}, wantStatus: 400,
			wantBody: `{"declared":["200","500"],"detail":"Prefer: code=418 is not a status this operation declares","status":400,"title":"Bad Request","type":"about:blank"}`},
		{name: "a delete of an id with no record is the spec's 404 in its shape", fixture: "features30", method: "DELETE", target: "/books/3", wantStatus: 404, wantBody: `{"code":7,"message":"it went wrong"}`},
		{name: "a delete answers its 204", fixture: "features30", method: "DELETE", target: "/books/2", wantStatus: 204, wantBody: "-"},
		{name: "and the record is gone", fixture: "features30", method: "GET", target: "/books/2", wantStatus: 404},
		{name: "a text response", fixture: "features30", method: "GET", target: "/health", wantStatus: 200, wantBody: "ok", wantType: "text/plain"},
		{name: "an optional body may be left out", fixture: "features30", method: "POST", target: "/search", wantStatus: 200, wantContains: []string{`"hits":[`}},
		{name: "an inline body schema is checked", fixture: "features30", violations: true, method: "POST", target: "/search", headers: json,
			body: `{"q":"","limit":0}`, wantStatus: 400, wantContains: []string{`$.limit: exclusiveMinimum`, `$.q: minLength`}},
		{name: "a body is checked through a cycle of models", fixture: "features30", violations: true, method: "POST", target: "/books", headers: json,
			body: `{"id":4,"title":"x","author":{"name":"a","books":[{"id":"z"}]}}`, wantStatus: 422,
			wantContains: []string{`$.author.books[0]: required`, `$.author.books[0].id: type: z has type \"string\", want \"integer\"`}},
		{name: "a valid body through a cycle of models", fixture: "features30", method: "POST", target: "/books", headers: json,
			body: `{"id":4,"title":"x","author":{"name":"a","books":[{"id":5,"title":"y"}]}}`, wantStatus: 201,
			wantContains: []string{`"author":{"books":[{"id":5,"title":"y"}],"name":"a"}`}},
		{name: "the declared 422 answers a bad body in the spec's shape", fixture: "features30", method: "POST", target: "/books", headers: json,
			body: `{"title":"x"}`, wantStatus: 422, wantBody: `{"code":7,"message":"it went wrong"}`},

		// 3.1 features: type arrays, $ref chains, components' requestBodies, responses and examples.
		{name: "a named example from components", fixture: "features31", method: "GET", target: "/vehicles", wantStatus: 200,
			wantContains: []string{`"vin":"1HGCM82633A004352"`, `"kind":"van"`, `"plate":null`}},
		{name: "a filter by an enum parameter, other parameters ignored", fixture: "features31", method: "GET", target: "/vehicles?kind=car&limit=1", wantStatus: 200,
			wantContains: []string{`"vin":"5YJSA1E26HF000337"`}, wantLacks: []string{`"kind":"van"`}},
		{name: "a lookup with no 404 declared", fixture: "features31", method: "GET", target: "/vehicles/NOPE", wantStatus: 404, wantBody: "-"},
		{name: "a lookup by the field of the same name", fixture: "features31", method: "GET", target: "/vehicles/1HGCM82633A004352", wantStatus: 200, wantContains: []string{`"kind":"van"`}},
		{name: "additionalProperties false refuses an extra field", fixture: "features31", violations: true, method: "POST", target: "/vehicles", headers: json,
			body: `{"vin":"1HGCM82633A004352","kind":"car","extra":1}`, wantStatus: 400, wantContains: []string{`unexpected additional properties [\"extra\"]`}},
		{name: "a $ref chain is followed to its end", fixture: "features31", violations: true, method: "POST", target: "/vehicles", headers: json,
			body: `{"vin":"1HGCM82633A004352","kind":"car","depot":{"region":"east"}}`, wantStatus: 400, wantContains: []string{"$.depot.region: validating Region.json: enum"}},
		{name: "a declared JSON type other than application/json is served as declared", fixture: "features31", method: "POST", target: "/vehicles", headers: json,
			body: `{"vin":"1HGCM82633A004352","kind":"car","extra":1}`, wantStatus: 400, wantType: "application/problem+json"},
		{name: "a type array admits null", fixture: "features31", method: "POST", target: "/vehicles", headers: json,
			body: `{"vin":"1HGCM82633A004352","kind":"car","plate":null}`, wantStatus: 201, wantContains: []string{`"plate":null`}},
		{name: "minItems on an inline array body", fixture: "features31", method: "PUT", target: "/vehicles/V1/trips", headers: json, body: `[]`, wantStatus: 422,
			wantContains: []string{`"error":"a trip is wrong"`}},
		{name: "a valid array body", fixture: "features31", method: "PUT", target: "/vehicles/V1/trips", headers: json, body: `[{"km":3.5}]`, wantStatus: 204, wantBody: "-"},

		// 3.2 features: the query method, a body from components/mediaTypes, and a querystring
		// parameter. liar decodes the whole query string as a form and checks it.
		{name: "a QUERY's body is held to its schema", fixture: "features32", method: "QUERY", target: "/books", headers: json, body: `{"text":""}`, wantStatus: 422,
			wantType: "application/problem+json", wantContains: []string{`"title":"not a search"`}},
		{name: "a QUERY with a body and a query string that fit answers its 200", fixture: "features32", method: "QUERY", target: "/books?page=2&tag=sf&tag=fantasy&anything=1", headers: json,
			body: `{"text":"dune","limit":1}`, wantStatus: 200, wantContains: []string{`"isbn":`}},
		{name: "a querystring field read as its type and refused", fixture: "features32", method: "QUERY", target: "/books?page=0", headers: json,
			body: `{"text":"dune"}`, wantStatus: 422, wantType: "application/problem+json", wantTrace: "querystring parameter q.page: minimum"},
		{name: "a querystring field that is not its type is refused", fixture: "features32", method: "QUERY", target: "/books?page=two", headers: json,
			body: `{"text":"dune"}`, wantStatus: 422, wantTrace: "querystring parameter q.page: type"},
		{name: "a querystring array takes every value of its key", fixture: "features32", method: "QUERY", target: "/books?tag=sf&tag=x", headers: json,
			body: `{"text":"dune"}`, wantStatus: 422, wantTrace: "querystring parameter q.tag[1]: minLength"},
		// additionalOperations are served under their own names.
		{name: "an additional operation is served under its method", fixture: "features32", method: "PURGE", target: "/books", wantStatus: 204, wantBody: "-"},
		{name: "a method name is sent as the spec spells it", fixture: "features32", method: "LOCK", target: "/books/9780441013593", wantStatus: 200, wantBody: `{"locked":true}`},
		// examples: liar reads dataValue before serializedValue. It reads serializedValue alone
		// only where it is the only one.
		{name: "an example's dataValue seeds a record", fixture: "features32", method: "GET", target: "/books/9780547928227", wantStatus: 200,
			wantContains: []string{`"title":"The Hobbit"`}},
		{name: "and its serializedValue beside it does not", fixture: "features32", method: "GET", target: "/books/0", wantStatus: 404},
		{name: "a text example's serializedValue is the body", fixture: "features32", method: "GET", target: "/health", wantStatus: 200, wantBody: "ok", wantType: "text/plain"},
		// itemSchema: the response streams, and each item is framed as its media type says.
		{name: "an itemSchema under text/event-stream is each event, its data drawn from contentSchema as JSON", fixture: "features32", method: "GET", target: "/events",
			wantStatus: 200, wantType: "text/event-stream", wantContains: []string{"event: changed\n", "retry: ", "\ndata: {\"author\":"}, wantLacks: []string{"data: \"{"}, wantLines: 12},
		{name: "an itemSchema under application/json-seq is a record separator, JSON and a newline an item", fixture: "features32", method: "GET", target: "/seq",
			wantStatus: 200, wantType: "application/json-seq", wantContains: []string{"\x1e{\"author\":"}, wantLines: 3},
		{name: "multipart/mixed is not streamed", fixture: "features32", method: "GET", target: "/parts", wantStatus: 200, wantBody: "-"},
		{name: "a text type whose items are not strings is not streamed", fixture: "features32", method: "GET", target: "/counts", wantStatus: 200, wantBody: "-"},
		{name: "an itemSchema under application/jsonl is a line of JSON an item", fixture: "features32", method: "GET", target: "/feed", wantStatus: 200, wantType: "application/jsonl",
			wantContains: []string{`{"author":`}, wantLines: 3},
		{name: "an itemSchema under another type is text, chunk after chunk", fixture: "features32", method: "GET", target: "/log", wantStatus: 200, wantType: "text/plain",
			wantLines: 3},
		// The defaultMapping of a discriminator chooses the alternative where the property is
		// absent or unmapped.
		{name: "a mapped value chooses its alternative", fixture: "features32", method: "POST", target: "/editions", headers: json,
			body: `{"format":"paper","pages":3}`, wantStatus: 201, wantBody: `{"format":"paper","pages":3}`},
		{name: "a mapped value is held to its alternative", fixture: "features32", method: "POST", target: "/editions", headers: json,
			body: `{"format":"paper","note":"signed"}`, wantStatus: 422, wantTrace: "pages"},
		{name: "an unmapped value is the default's", fixture: "features32", method: "POST", target: "/editions", headers: json,
			body: `{"format":"ebook","note":"signed"}`, wantStatus: 201, wantBody: `{"format":"ebook","note":"signed"}`},
		{name: "an unmapped value is held to the default", fixture: "features32", method: "POST", target: "/editions", headers: json,
			body: `{"format":"ebook"}`, wantStatus: 422, wantTrace: "note"},
		{name: "no value at all is the default's", fixture: "features32", method: "POST", target: "/editions", headers: json,
			body: `{"note":"signed"}`, wantStatus: 201, wantContains: []string{`"note":"signed"`}, wantLacks: []string{`"pages"`, `"minutes"`}},
	}
	// This is the path of the first server of each spec. The routes are served under it.
	base := map[string]string{"petstore3": "/api/v3", "features30": "/v2"}
	type key struct {
		fixture    string
		violations bool
	}
	// The parent test makes one import for each fixture and setting. Its folder then outlives
	// each subtest that serves from it.
	servers := map[key]*server.Server{}
	logs := map[key]*bytes.Buffer{}
	for _, tt := range tests {
		if k := (key{tt.fixture, tt.violations}); servers[k] == nil {
			servers[k], logs[k] = importAndServe(t, tt.fixture, tt.violations)
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k := key{tt.fixture, tt.violations}
			logs[k].Reset()
			var body *strings.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			var r *http.Request
			if body != nil {
				r = httptest.NewRequest(tt.method, base[tt.fixture]+tt.target, body)
			} else {
				r = httptest.NewRequest(tt.method, base[tt.fixture]+tt.target, nil)
			}
			for h, v := range tt.headers {
				r.Header.Set(h, v)
			}
			w := httptest.NewRecorder()
			servers[k].ServeHTTP(w, r)
			got := w.Body.String()
			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s\nlog:\n%s", w.Code, tt.wantStatus, got, logs[k])
			}
			if marker := w.Header().Get("Liar"); marker != "" {
				t.Errorf("Liar = %q: liar answered, not the imported route\n%s", marker, got)
			}
			switch tt.wantBody {
			case "":
			case "-":
				if got != "" {
					t.Errorf("body = %q, want none", got)
				}
			default:
				if !testutil.SameJSON(t, got, tt.wantBody) {
					t.Errorf("body =\n%s\nwant\n%s", got, tt.wantBody)
				}
			}
			for _, w := range tt.wantContains {
				if !strings.Contains(got, w) {
					t.Errorf("body lacks %q:\n%s", w, got)
				}
			}
			for _, w := range tt.wantLacks {
				if strings.Contains(got, w) {
					t.Errorf("body has %q:\n%s", w, got)
				}
			}
			if tt.wantType != "" && !strings.HasPrefix(w.Header().Get("Content-Type"), tt.wantType) {
				t.Errorf("Content-Type = %q, want %s", w.Header().Get("Content-Type"), tt.wantType)
			}
			for h, v := range tt.wantHeaders {
				if got := w.Header().Get(h); got != v {
					t.Errorf("%s = %q, want %q", h, got, v)
				}
			}
			if n := nonEmptyLines(got); tt.wantLines > 0 && n != tt.wantLines {
				t.Errorf("body has %d lines that are not empty, want %d:\n%s", n, tt.wantLines, got)
			}
			if tt.wantTrace != "" && !strings.Contains(logs[k].String(), tt.wantTrace) {
				t.Errorf("log lacks %q:\n%s", tt.wantTrace, logs[k])
			}
		})
	}
}

// nonEmptyLines returns the number of lines in s that hold more than white space.
func nonEmptyLines(s string) int {
	n := 0
	for line := range strings.Lines(s) {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// TestImportedRoutesAllAnswer sends one request with no body to every route of every imported
// fixture. Each route must give an answer of its own: no 5xx, no liar marker, and JSON where
// the response says it is JSON.
func TestImportedRoutesAllAnswer(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{"petstore3", "features30", "features31", "features32", "shop", "collisions", "callbacks"} {
		t.Run(fixture, func(t *testing.T) {
			srv, log := importAndServe(t, fixture, false)
			table, err := srv.RouteTable()
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range table.Rows() {
				pattern, err := router.ParsePattern(row.Pattern)
				if err != nil {
					t.Fatal(err)
				}
				target := row.Pattern
				for _, seg := range pattern.Segments {
					if seg.Name != "" && strings.Contains(target, "{"+seg.Name+"}") {
						target = strings.Replace(target, "{"+seg.Name+"}", "1", 1)
					}
				}
				log.Reset()
				w := httptest.NewRecorder()
				srv.ServeHTTP(w, httptest.NewRequest(row.Method, target, nil))
				if w.Code >= 500 || w.Header().Get("Liar") != "" {
					t.Errorf("%s %s = %d (Liar %q): %s\n%s", row.Method, target, w.Code, w.Header().Get("Liar"), w.Body, log)
					continue
				}
				ct := w.Header().Get("Content-Type")
				docs := []string{w.Body.String()}
				// A JSON lines type has one JSON value on each line.
				if strings.Contains(ct, "jsonl") || strings.Contains(ct, "ndjson") {
					docs = strings.Split(strings.TrimSuffix(w.Body.String(), "\n"), "\n")
				}
				// A JSON text sequence has one JSON value after each record separator
				// (RFC 7464).
				if strings.Contains(ct, "json-seq") {
					docs = strings.Split(w.Body.String(), "\x1e")
				}
				for _, doc := range docs {
					if strings.Contains(ct, "json") && doc != "" && !json.Valid([]byte(doc)) {
						t.Errorf("%s %s answered JSON that does not parse: %s", row.Method, target, doc)
					}
				}
			}
		})
	}
}

// TestImportedMockSurvivesModelsNamedAfterItsOwnLocals checks that a schema can have any name.
// A model called after something that the generated files bind for themselves (respond, req, r,
// seed, validate and so on) must not take the place of that binding. testdata/openapi/collisions
// has a schema for each such name. Its mock must load with no warning from its own checks. It
// must answer every route, including a write, because only a write reaches the names that a
// route function binds.
func TestImportedMockSurvivesModelsNamedAfterItsOwnLocals(t *testing.T) {
	t.Parallel()
	srv, log := importAndServe(t, "collisions", false)
	table, err := srv.RouteTable()
	if err != nil {
		t.Fatal(err)
	}
	if got := table.Warnings(); len(got) > 0 {
		t.Errorf("the imported mock's own checks report %q", got)
	}
	for _, row := range table.Rows() {
		target := strings.Replace(row.Pattern, "{id}", "1", 1)
		log.Reset()
		var body *strings.Reader
		if row.Method == http.MethodPost {
			body = strings.NewReader(`{"id":7,"label":"mine"}`)
		} else {
			body = strings.NewReader("")
		}
		r := httptest.NewRequest(row.Method, target, body)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		want := http.StatusOK
		if row.Method == http.MethodPost {
			want = http.StatusCreated
		}
		if w.Code != want || w.Header().Get("Liar") != "" {
			t.Errorf("%s %s = %d (Liar %q), want %d: %s", row.Method, target, w.Code, w.Header().Get("Liar"), want, firstLine(w.Body.String()))
		}
	}
}

// TestImportedErrorModelNamedAfterItsParameter uses the errors of the collisions fixture. They
// share a schema named status, and lib/errors.jsonnet answers with it from inside at(status),
// whose parameter is also named status. A lookup that finds nothing must still answer with the
// example of the error.
func TestImportedErrorModelNamedAfterItsParameter(t *testing.T) {
	t.Parallel()
	srv, log := importAndServe(t, "collisions", false)
	for _, target := range []string{"/owners/999", "/std/999"} {
		log.Reset()
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		if w.Code != http.StatusNotFound || w.Body.String() != `{"message":"no such record"}` {
			t.Errorf("GET %s = %d %s, want 404 with the status schema's example\n%s", target, w.Code, w.Body, log)
		}
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// copyTree copies the tree at src to a folder of the test's own and returns that folder.
func copyTree(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, b := range testutil.ReadTree(t, src) {
		testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(rel)), string(b))
	}
	return dir
}

// coverageFixture is a mock that liar import wrote and that was then edited by hand until it
// covers every element of its spec.
var coverageFixture = testutil.RootPath("testdata/coverage/accounts")

// TestImportSeedsPassingTests checks that liar import writes tests/ with only the tests that
// the mock it wrote passes. It also checks that the import ends with the count that liar test
// --coverage starts from.
func TestImportSeedsPassingTests(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	spec := must(filepath.Abs(filepath.Join(specs, "todo-statuses", "openapi.yaml")))
	stdout, stderr, code := runIn(t, dir, "import", spec)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if !strings.Contains(stdout, filepath.Join("tests", "accounts.seed.json")+"\n") {
		t.Errorf("stdout names no tests/accounts.seed.json:\n%s", stdout)
	}
	if !strings.Contains(stderr, "liar import: coverage: 17 of 24 spec elements shown by a test or a record; liar test --coverage lists what is open\n") {
		t.Errorf("stderr has no coverage line:\n%s", stderr)
	}
	testutil.WriteFile(t, filepath.Join(dir, "openapi.yaml"), string(must(os.ReadFile(spec))))
	out, _, code := runIn(t, dir, "test", "--coverage", filepath.Join(dir, "liar.jsonnet"))
	if code != 3 || strings.Contains(out, ", step ") || !strings.Contains("\n"+out, "\nopen ") {
		t.Errorf("liar test --coverage on a fresh import: exit %d, want 3 with an element open and no test failing:\n%s", code, out)
	}
}

// TestImportWritesTheExamplesTheMockAnswers checks that liar import writes an example test for
// each request example that its mock answers as the spec says. It also checks that the import
// names the one example that the mock does not answer so.
func TestImportWritesTheExamplesTheMockAnswers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	spec := must(filepath.Abs(filepath.Join(specs, "request-examples", "openapi.yaml")))
	stdout, stderr, code := runIn(t, dir, "import", spec)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	for _, f := range []string{"notes.seed.json", "notes.example.json"} {
		if !strings.Contains(stdout, filepath.Join("tests", f)+"\n") {
			t.Errorf("stdout names no tests/%s:\n%s", f, stdout)
		}
	}
	refused := `liar import: not written, as the mock does not answer the spec's example as the spec says: test "POST /notes with the example empty answers 201", step 1 (POST /notes): answered 400, not 201`
	if !strings.Contains(stderr, refused) {
		t.Errorf("stderr does not name the example the mock refuses:\n%s", stderr)
	}
	if strings.Count(stderr, "not written, as the mock") != 1 {
		t.Errorf("stderr names more than the one example the mock refuses:\n%s", stderr)
	}
	files, problems := coverage.ReadTests(dir)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	var written []string
	for _, f := range files {
		if f.Name == "tests/notes.example.json" {
			for _, c := range f.Tests.Tests {
				written = append(written, c.Name)
			}
		}
	}
	want := []string{
		"POST /notes with the example serialized answers 201",
		"POST /notes with the example short answers 201",
		"PUT /notes/{noteId} with its example answers 200",
	}
	if !slices.Equal(written, want) {
		t.Errorf("tests/notes.example.json holds %q, want %q", written, want)
	}
}

// TestImportSeedsNestedPaths checks that liar import seeds a path below a parent. The parent
// comes from the same seed record as the key of the path. Every test that the import writes
// must pass.
func TestImportSeedsNestedPaths(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	spec := must(filepath.Abs(filepath.Join(specs, "stateful-paths", "openapi.yaml")))
	if _, stderr, code := runIn(t, dir, "import", spec); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	files, problems := coverage.ReadTests(dir)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	nested := 0
	for _, f := range files {
		for _, c := range f.Tests.Tests {
			for _, st := range c.Steps {
				if strings.Count(st.Path, "/") >= 4 {
					nested++
				}
			}
		}
	}
	if nested == 0 {
		t.Error("no seed test sends a path below a parent")
	}
	testutil.WriteFile(t, filepath.Join(dir, "openapi.yaml"), string(must(os.ReadFile(spec))))
	if out, _, _ := runIn(t, dir, "test", filepath.Join(dir, "liar.jsonnet")); strings.Contains(out, ", step ") {
		t.Errorf("a seed test fails:\n%s", out)
	}
}
