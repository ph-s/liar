package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/coverage"
	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// liarTestFixtures is the folder of hand-written mocks that liar test runs. They include a mock
// with no spec, a liar.json, a router in .liar/, a router that reads a variable, and a route
// that never answers.
var liarTestFixtures = testutil.RootPath("testdata/liartest")

// copyFixture copies coverageFixture to a folder of the test's own and applies each edit. An
// edit replaces old with new in the text of a file, and it must change the text.
func copyFixture(t *testing.T, edits ...fixtureEdit) string {
	t.Helper()
	dir := copyTree(t, coverageFixture)
	applyEdits(t, dir, edits...)
	return dir
}

func applyEdits(t *testing.T, dir string, edits ...fixtureEdit) {
	t.Helper()
	for _, e := range edits {
		path := filepath.Join(dir, filepath.FromSlash(e.file))
		was, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		now := strings.Replace(string(was), e.old, e.new, 1)
		if now == string(was) {
			t.Fatalf("the edit of %s changes nothing: %q is not in it", e.file, e.old)
		}
		testutil.WriteFile(t, path, now)
	}
}

type fixtureEdit struct{ file, old, new string }

// checkFixture runs liar test --coverage on the mock in dir, against the spec that its router
// names.
func checkFixture(t *testing.T, dir string) *coverage.Result {
	t.Helper()
	router := filepath.Join(dir, "liar.jsonnet")
	m, err := newTestMock(eval.Options{RouterPath: router}, defaultTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	r, err := testResult(m, router, true, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func openElements(r *coverage.Result) []string {
	var out []string
	for _, o := range r.Elements {
		if o.Unserved == "" && !o.Covered() {
			out = append(out, o.ID())
		}
	}
	return out
}

// TestTheFixtureCoversItsSpec checks three things about the hand-written fixture. A test or a
// record shows every element, no test fails, and the assumed tests are counted.
func TestTheFixtureCoversItsSpec(t *testing.T) {
	t.Parallel()
	r := checkFixture(t, copyFixture(t))
	if !r.Done() {
		t.Fatalf("not done:\n%s", strings.Join(r.Lines(), "\n"))
	}
	covered, openN, unserved := r.Counts()
	if covered != 24 || openN != 0 || unserved != 0 {
		t.Errorf("counts = %d covered, %d open, %d unserved; want 24, 0, 0", covered, openN, unserved)
	}
	if len(r.Assumed) != 3 {
		t.Errorf("assumed = %q, want 3 tests", r.Assumed)
	}
	passed, total := r.Tests()
	want := []string{
		fmt.Sprintf("tests: %d of %d passed; 3 assumed what the spec does not say", passed, total),
		"coverage: 24 of 24 spec elements shown by a test or a record",
	}
	if lines := r.Lines(); !slices.Equal(lines, want) || passed != total {
		t.Errorf("lines = %q, want %q", lines, want)
	}
}

// TestWhatLeavesAnElementOpen checks what the coverage check rests on. Only a test that passes,
// or a record, shows an element. So each way of leaving the work undone leaves something open
// or failed. Deleting a mark with no code under it is one of these ways.
func TestWhatLeavesAnElementOpen(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		edits      []fixtureEdit
		wantOpen   []string
		wantFailed string
	}{
		{
			name: "a refusal's code removed, its mark gone too",
			edits: []fixtureEdit{{"routes/accounts.jsonnet",
				"else if !std.member(['EUR', 'USD'], std.get(rec, 'currency', '')) then '422'\n", ""}},
			wantOpen:   []string{"response POST /accounts 422"},
			wantFailed: `test "a currency the bank does not hold is refused", step 1 (POST /accounts): answered 201, not 422`,
		},
		{
			name: "a test removed",
			edits: []fixtureEdit{{"tests/accounts.test.json",
				`{ "name": "an account that is not there", "steps": [{ "method": "GET", "path": "/accounts/nope", "status": 404 }] },`, ""}},
			wantOpen: []string{"response GET /accounts/{id} 404"},
		},
		{
			name: "a route that answers a field of the wrong type",
			edits: []fixtureEdit{{"routes/accounts.jsonnet",
				"'200': { status: 200, body: found },", "'200': { status: 200, body: found { owner: 7 } },"}},
			wantOpen: []string{"response GET /accounts/{id} 200 application/json"},
		},
		{
			name: "a test whose body breaks the request schema",
			edits: []fixtureEdit{{"tests/accounts.test.json",
				`"body": { "id": "acc-bo", "owner": "Bo", "currency": "USD" }`, `"body": { "id": "acc-bo", "owner": 7, "currency": "USD" }`}},
			wantOpen:   []string{"response POST /accounts 201 application/json"},
			wantFailed: `test "Bo opens an account, then reads it back", step 1 (POST /accounts): answered 400, not 201`,
		},
		{
			name: "a status asked for with Prefer: code=",
			edits: []fixtureEdit{{"tests/accounts.test.json",
				`{ "method": "DELETE", "path": "/accounts/acc-bank", "status": 409 }`,
				`{ "method": "DELETE", "path": "/accounts/acc-bank", "headers": { "Prefer": "code=409" }, "status": 409 }`}},
			wantOpen: []string{"response DELETE /accounts/{id} 409"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := checkFixture(t, copyFixture(t, tt.edits...))
			if r.Done() {
				t.Fatal("done, with the work undone")
			}
			got := openElements(r)
			for _, w := range tt.wantOpen {
				if !slices.Contains(got, w) {
					t.Errorf("open = %q, want it to hold %q", got, w)
				}
			}
			if tt.wantFailed != "" && !slices.ContainsFunc(r.Failed, func(f string) bool { return strings.HasPrefix(f, tt.wantFailed) }) {
				t.Errorf("failed = %q, want one starting %q", r.Failed, tt.wantFailed)
			}
		})
	}
}

// TestPreferShowsAStatusTheSpecGivesNoConditionFor checks the one case where Prefer: code=
// counts: a status that is not part of the route's own logic, such as a 401 that the spec only
// names. A refusal that the spec states, such as a 409, needs code that reaches it. See
// TestWhatLeavesAnElementOpen.
func TestPreferShowsAStatusTheSpecGivesNoConditionFor(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, fixtureEdit{"tests/accounts.test.json",
		`{ "name": "an account opened with no credentials is refused", "steps": [{ "method": "POST", "path": "/accounts", "body": { "id": "acc-x", "owner": "X", "currency": "EUR" }, "status": 401 }] },`,
		`{ "name": "an account opened with no credentials is refused", "steps": [{ "method": "POST", "path": "/accounts", "headers": { "Authorization": "Bearer x", "Prefer": "code=401" }, "body": { "id": "acc-x", "owner": "X", "currency": "EUR" }, "status": 401 }] },`})
	r := checkFixture(t, dir)
	if !r.Done() {
		t.Fatalf("not done:\n%s", strings.Join(r.Lines(), "\n"))
	}
	for _, o := range r.Elements {
		if o.ID() == "response POST /accounts 401" && (!o.Preferable || o.By != "an account opened with no credentials is refused") {
			t.Errorf("401: preferable %v, shown by %q", o.Preferable, o.By)
		}
		if o.ID() == "response POST /accounts 409" && o.Preferable {
			t.Error("409 is a route's own logic, and Prefer: code= must not show it")
		}
	}
}

// TestATestsFileThatDoesNotReadIsAProblem checks that a tests/ file with a field that the
// format does not have gives a problem. The problem names the file and the format. liar does
// not skip the file in silence.
func TestATestsFileThatDoesNotReadIsAProblem(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t)
	testutil.WriteFile(t, filepath.Join(dir, "tests", "typo.json"), `{"test": []}`)
	r := checkFixture(t, dir)
	if r.Done() || len(r.Problems) != 1 || !strings.HasPrefix(r.Problems[0], "tests/typo.json: ") || !strings.Contains(r.Problems[0], `a tests file is {"cast"`) {
		t.Errorf("problems = %q, want one naming tests/typo.json and the format", r.Problems)
	}
}

// TestLiarTest checks the exit codes of liar test and what it prints, on any mock. On stdout it
// prints the failed steps, then with --coverage the open elements, then the counts. It finds
// its router as check finds one, and its tests/ is the one beside the router.
//
// Each row names the router by its path, and {dir} stands for the copy of the fixture that the
// test makes. runIn gives the command its folder, and the default lookup reads the folder of
// the process itself. exit-codes.txtar and default-router.txtar check that lookup through the
// real main.
func TestLiarTest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// fixture is the folder that the row copies: a folder under testdata/liartest, or
		// coverageFixture.
		fixture  string
		args     []string
		edits    []fixtureEdit
		remove   string // a path under the copy to delete before the run
		wantCode int
		wantOut  []string
		lacksOut []string
		wantErr  []string
	}{
		{
			name:     "a hand-written router with no spec and passing tests exits 0",
			fixture:  "hand",
			args:     []string{"test", "{dir}/liar.jsonnet"},
			wantOut:  []string{"tests: 2 of 2 passed\n"},
			lacksOut: []string{"coverage:"},
		},
		{
			name:     "a failing test exits 3 and names the step first",
			fixture:  "hand",
			args:     []string{"test", "{dir}/liar.jsonnet"},
			edits:    []fixtureEdit{{"tests/notes.test.json", `"path": "/notes", "body": { "text": "hi" }, "status": 201`, `"path": "/notes", "body": { "text": "hi" }, "status": 200`}},
			wantCode: 3,
			wantOut:  []string{"test \"a note is written\", step 1 (POST /notes): answered 201, not 200: {\"text\":\"hi\"}\ntests: 1 of 2 passed\n"},
		},
		{
			name:     "no tests exits 3 and says so",
			fixture:  "hand",
			args:     []string{"test", "{dir}/liar.jsonnet"},
			remove:   "tests",
			wantCode: 3,
			wantOut:  []string{"tests: 0 of 0 passed; tests/ beside the router holds no test; write one in tests/<name>.test.json\n"},
		},
		{
			name:    "--coverage on the accounts fixture exits 0",
			args:    []string{"test", "--coverage", "{dir}/liar.jsonnet"},
			wantOut: []string{"; 3 assumed what the spec does not say\ncoverage: 24 of 24 spec elements shown by a test or a record\n"},
		},
		{
			name:    "the spec given is read",
			args:    []string{"test", "--coverage", "--spec", "openapi.yaml", "{dir}/liar.jsonnet"},
			wantOut: []string{"coverage: 24 of 24"},
		},
		{
			name:     "without --coverage an open element is not listed and does not fail the run",
			args:     []string{"test", "{dir}/liar.jsonnet"},
			edits:    []fixtureEdit{{"tests/accounts.test.json", `{ "name": "an account that is not there", "steps": [{ "method": "GET", "path": "/accounts/nope", "status": 404 }] },`, ""}},
			lacksOut: []string{"open ", "coverage:"},
		},
		{
			name:     "a file of tests/ that does not read exits 3 and names it",
			fixture:  "hand",
			args:     []string{"test", "{dir}/liar.jsonnet"},
			edits:    []fixtureEdit{{"tests/notes.test.json", `{ "name": "the mock is up",`, `{ "name": "the mock is up", "expect": 1,`}},
			wantCode: 3,
			wantOut:  []string{"tests/notes.test.json: json: unknown field \"expect\""},
		},
		{
			name: "--coverage with an element open exits 3 and lists it after the failures",
			args: []string{"test", "--coverage", "{dir}/liar.jsonnet"},
			edits: []fixtureEdit{{"routes/accounts.jsonnet",
				"else if !std.member(['EUR', 'USD'], std.get(rec, 'currency', '')) then '422'\n", ""}},
			wantCode: 3,
			wantOut: []string{
				"test \"a currency the bank does not hold is refused\", step 1 (POST /accounts): answered 201, not 422",
				"\nopen response POST /accounts 422: a request it answers 422 without Prefer: code=; the spec says: ",
				"; routes/accounts.jsonnet (spec line 19)\n",
				"\ncoverage: 23 of 24 spec elements",
			},
		},
		{
			name: "--coverage on a router naming no spec exits 3 and asks for --spec",
			args: []string{"test", "--coverage", "{dir}/liar.jsonnet"},
			edits: []fixtureEdit{{"liar.jsonnet",
				"liar import wrote these files from openapi.yaml, once", "written by hand"}},
			wantCode: 3,
			wantErr:  []string{"liar test: liar.jsonnet names no spec it was imported from; give the spec: liar test --coverage --spec <spec>"},
		},
		{
			name:     "--coverage on a hand-written router with no --spec exits 3 and names --spec",
			fixture:  "hand",
			args:     []string{"test", "--coverage", "{dir}/liar.jsonnet"},
			wantCode: 3,
			wantErr:  []string{"liar test --coverage --spec <spec>"},
		},
		{
			name:     "--coverage on a liar.json with no --spec exits 3 and names --spec",
			fixture:  "json",
			args:     []string{"test", "--coverage", "{dir}/liar.json"},
			wantCode: 3,
			wantErr:  []string{"liar test: liar.json holds no comment, so it names no spec; give the spec: liar test --coverage --spec <spec>"},
		},
		{
			name:     "--spec without --coverage is a usage error naming --coverage",
			fixture:  "hand",
			args:     []string{"test", "--spec", "openapi.yaml", "{dir}/liar.jsonnet"},
			wantCode: 2,
			wantErr:  []string{"liar test: --spec names the spec --coverage reads; give --coverage too"},
		},
		{
			name:     "a spec that does not read exits 3",
			args:     []string{"test", "--coverage", "--spec", "missing.yaml", "{dir}/liar.jsonnet"},
			wantCode: 3,
			wantErr:  []string{"liar test: ", "missing.yaml"},
		},
		{
			name:     "a spec by a scheme liar does not read is a usage error",
			args:     []string{"test", "--coverage", "--spec", "ftp://x/openapi.yaml", "{dir}/liar.jsonnet"},
			wantCode: 2,
			wantErr:  []string{"not ftp://"},
		},
		{
			name:    "a router named liar.json exits 0",
			fixture: "json",
			args:    []string{"test", "{dir}/liar.json"},
			wantOut: []string{"tests: 1 of 1 passed\n"},
		},
		{
			name:     "a router in .liar/ runs the tests/ beside it, not the working folder's",
			fixture:  "dotliar",
			args:     []string{"test", "{dir}/.liar/liar.jsonnet"},
			wantOut:  []string{"tests: 1 of 1 passed\n"},
			lacksOut: []string{"in the working folder"},
		},
		{
			name:    "a router that reads std.extVar, given --var, exits 0",
			fixture: "extvar",
			args:    []string{"test", "--var", "base=/v1", "{dir}/liar.jsonnet"},
			wantOut: []string{"tests: 1 of 1 passed\n"},
		},
		{
			name:     "a router that reads std.extVar, without --var, does not load and exits 3",
			fixture:  "extvar",
			args:     []string{"test", "{dir}/liar.jsonnet"},
			wantCode: 3,
			// Jsonnet's own error, verbatim, as every command prints it.
			wantErr: []string{"RUNTIME ERROR: Undefined external variable: base"},
		},
		{
			name:     "a router that does not load exits 3",
			args:     []string{"test", "{dir}/liar.jsonnet"},
			edits:    []fixtureEdit{{"liar.jsonnet", "checks:: import", "bad: undefined_variable,\n  checks:: import"}},
			wantCode: 3,
			wantErr:  []string{"RUNTIME ERROR: ", "Unknown variable: undefined_variable"},
		},
		{
			name:     "a router that is missing exits 3",
			fixture:  "hand",
			args:     []string{"test", "{dir}/missing.jsonnet"},
			wantCode: 3,
			wantErr:  []string{"missing.jsonnet"},
		},
		{
			name:     "a step that runs past --timeout is answered 504 and fails",
			fixture:  "slow",
			args:     []string{"test", "--timeout", "100ms", "{dir}/liar.jsonnet"},
			wantCode: 3,
			wantOut:  []string{`test "a route that never answers", step 1 (GET /forever): answered 504, not 200`},
		},
		{
			name:     "two liar files are a usage error",
			fixture:  "hand",
			args:     []string{"test", "{dir}/liar.jsonnet", "{dir}/liar.jsonnet"},
			wantCode: 2,
			wantErr:  []string{"expected one file, got 2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := coverageFixture
			if tt.fixture != "" {
				src = filepath.Join(liarTestFixtures, tt.fixture)
			}
			dir := copyTree(t, src)
			applyEdits(t, dir, tt.edits...)
			if tt.remove != "" {
				if err := os.RemoveAll(filepath.Join(dir, tt.remove)); err != nil {
					t.Fatal(err)
				}
			}
			args := make([]string, len(tt.args))
			for i, a := range tt.args {
				args[i] = strings.ReplaceAll(a, "{dir}", dir)
			}
			stdout, stderr, code := runIn(t, dir, args...)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tt.wantCode, stdout, stderr)
			}
			for _, w := range tt.wantOut {
				if !strings.Contains(stdout, w) {
					t.Errorf("stdout does not hold %q:\n%s", w, stdout)
				}
			}
			for _, w := range tt.lacksOut {
				if strings.Contains(stdout, w) {
					t.Errorf("stdout holds %q:\n%s", w, stdout)
				}
			}
			for _, w := range tt.wantErr {
				if !strings.Contains(stderr, w) {
					t.Errorf("stderr does not hold %q:\n%s", w, stderr)
				}
			}
		})
	}
}

// TestTestStopsALoadPastTimeout checks that liar test exits 4 when the load of the router runs
// past --timeout, as liar check does, and that it says so.
func TestTestStopsALoadPastTimeout(t *testing.T) {
	t.Parallel()
	router := testutil.Root(t, "testdata/routers/load-forever.jsonnet")
	_, stderr, code := run(t, "test", "--timeout", "100ms", router)
	if code != 4 {
		t.Fatalf("exit %d, want 4\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "liar test: the router did not finish loading within 100ms") {
		t.Errorf("stderr %q, want it to say the load did not finish within 100ms", stderr)
	}
}
