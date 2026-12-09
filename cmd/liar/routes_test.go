package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

var validateFixtures = testutil.RootPath("testdata/validate")

// importedPetstore returns a folder with a fresh liar import of the Petstore,
// and the files of a validate fixture laid over it. The result looks like the
// folder an agent leaves after it writes its records.
func importedPetstore(t *testing.T, fixture string) string {
	t.Helper()
	dir := t.TempDir()
	if _, stderr, code := runIn(t, dir, "import", filepath.Join(specs, "petstore3", "openapi.yaml")); code != 0 {
		t.Fatalf("liar import: exit %d\n%s", code, stderr)
	}
	src := filepath.Join(validateFixtures, fixture)
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "want.stderr" {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

var dirPath = regexp.MustCompile(`\$DIR/[^\s:]*`)

// wantStderr returns the want.stderr file of a fixture, with $DIR replaced by
// dir. prefix reports whether the text is only the start of what is printed.
func wantStderr(t *testing.T, fixture, dir string) (want string, prefix bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(validateFixtures, fixture, "want.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	// The fixtures write a path with slashes. The evaluator prints the host's
	// separator.
	want = dirPath.ReplaceAllStringFunc(string(b), func(m string) string {
		return dir + filepath.FromSlash(strings.TrimPrefix(m, "$DIR"))
	})
	want = strings.ReplaceAll(want, "$DIR", dir)
	if rest, ok := strings.CutSuffix(want, "...\n"); ok {
		return rest, true
	}
	return want, false
}

// TestCheckAndRoutesReportTheSame checks what liar check reports for each way
// an agent's records can be wrong. Each report names its file, record and
// field. liar check exits 3 exactly when it reports anything, and prints
// nothing on stdout. liar routes prints the same lines beside its table and
// exits 0.
func TestCheckAndRoutesReportTheSame(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fixture string
		want3   bool
	}{
		{"clean", false},
		{"misspelt", true},
		{"wrong-type", true},
		{"duplicate", true},
		{"dangling", true},
		{"not-array", true},
		{"not-object", true},
		{"raises", true},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			dir := importedPetstore(t, tt.fixture)
			want, prefix := wantStderr(t, tt.fixture, dir)
			for _, cmd := range []string{"check", "routes"} {
				args := []string{cmd, filepath.Join(dir, "liar.jsonnet")}
				stdout, got, code := run(t, args...)
				checkExit3(t, code, cmd == "check" && tt.want3)
				if prefix && !strings.HasPrefix(got, want) || !prefix && got != want {
					t.Errorf("liar %v printed:\n%s\nwant:\n%s", args, got, want)
				}
				if table := strings.Contains(stdout, "/pet/{petId}\n"); table != (cmd == "routes") || cmd == "check" && stdout != "" {
					t.Errorf("liar %v printed on stdout:\n%s", args, stdout)
				}
			}
		})
	}
}

func checkExit3(t *testing.T, code int, want3 bool) {
	t.Helper()
	if want := map[bool]int{true: 3, false: 0}[want3]; code != want {
		t.Fatalf("exit %d, want %d", code, want)
	}
}

// TestRoutesRouters checks what liar check and liar routes say about a router
// of its own, not an imported one. A route warning fails check, as a problem
// from a check does. A router that does not load, or a file that does not
// exist, is the input's fault (3) on both commands.
func TestRoutesRouters(t *testing.T) {
	tests := []struct {
		name       string
		cmd        string
		router     string
		args       []string
		wantCode   int
		wantStderr string
	}{
		{"liar's own syntax", "check", testutil.Root(t, "examples/minimal/liar.jsonnet"), nil, 0, ""},
		{"Express habits warn", "check", testutil.Root(t, "testdata/routers/express.jsonnet"), nil, 3, `liar: warning: route "/f/*": segment "*" is Express syntax`},
		{"Express habits, in routes", "routes", testutil.Root(t, "testdata/routers/express.jsonnet"), nil, 0, `liar: warning: route "/f/*": segment "*" is Express syntax`},
		{"checks that report", "check", testutil.Root(t, "testdata/routers/checks.jsonnet"), nil, 3, "liar: warning: users[1].id: 1 is also users[0]'s id\n"},
		{"a hidden field near one liar reads", "check", testutil.Root(t, "testdata/routers/hidden-typos.jsonnet"), nil, 3, `liar: warning: hidden field "check::" is not one liar reads; did you mean "checks::"?`},
		{"checks of the wrong shape", "check", testutil.Root(t, "testdata/routers/checks-not-array.jsonnet"), nil, 3, "liar: warning: the hidden `checks::` field must be an array of strings, got string\n"},
		{"a Jsonnet error", "routes", testutil.Root(t, "testdata/routers/malformed.jsonnet"), nil, 3, "RUNTIME ERROR: "},
		{"a Jsonnet error, in check", "check", testutil.Root(t, "testdata/routers/malformed.jsonnet"), nil, 3, "RUNTIME ERROR: "},
		{"two patterns that tie", "routes", testutil.Root(t, "testdata/routers/ambiguous.jsonnet"), nil, 3, "liar routes: ambiguous routes"},
		{"no routes at all", "routes", testutil.Root(t, "testdata/routers/empty.jsonnet"), nil, 0, "liar: the router declares no routes\n"},
		{"no routes at all, in check", "check", testutil.Root(t, "testdata/routers/empty.jsonnet"), nil, 0, ""},
		{"no such file", "routes", testutil.Root(t, "testdata/routers/no-such-router.jsonnet"), nil, 3, "liar routes: liar file: "},
		{"no such file, in check", "check", testutil.Root(t, "testdata/routers/no-such-router.jsonnet"), nil, 3, "liar check: liar file: "},
		{"a load past --timeout", "routes", testutil.Root(t, "testdata/routers/load-forever.jsonnet"), []string{"--timeout", "50ms"}, 4, "did not finish loading within 50ms"},
		{"a load past --timeout, in check", "check", testutil.Root(t, "testdata/routers/load-forever.jsonnet"), []string{"--timeout", "50ms"}, 4, "did not finish loading within 50ms"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, code := run(t, append([]string{tt.cmd, tt.router}, tt.args...)...)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\n%s", code, tt.wantCode, stderr)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("stderr:\n%s\nwant it to contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestRoutesPrintsTheTable(t *testing.T) {
	t.Parallel()
	got, errb, code := run(t, "routes", testutil.Root(t, "examples/minimal/liar.jsonnet"))
	if code != 0 {
		t.Fatalf("liar routes: exit %d\n%s", code, errb)
	}
	for _, want := range []string{"GET  /health", "GET  /users/{id}"} {
		if !strings.Contains(got, want) {
			t.Errorf("route table = %q, want a line %q", got, want)
		}
	}
	if strings.Contains(errb, "listening") {
		t.Fatal("liar routes must not start a server")
	}
}

// Every fixture spec, freshly imported, has nothing to report. The seed records
// that import writes agree with the checks that import writes.
func TestImportedMocksValidateClean(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{"petstore3", "features30", "features31", "features32", "shop"} {
		t.Run(fixture, func(t *testing.T) {
			matches, _ := filepath.Glob(filepath.Join(specs, fixture, "openapi.*"))
			dir := t.TempDir()
			_, importErr, code := runIn(t, dir, append([]string{"import"}, matches...)...)
			if code != 0 {
				t.Fatalf("liar import: exit %d\n%s", code, importErr)
			}
			if strings.Contains(importErr, "liar check reports") {
				t.Errorf("liar import reported problems in what it wrote:\n%s", importErr)
			}
			if _, stderr, code := run(t, "check", filepath.Join(dir, "liar.jsonnet")); code != 0 {
				t.Errorf("liar check: exit %d\n%s", code, stderr)
			}
		})
	}
}

// A spec whose own example breaks its schema is still imported. import says so
// at once, in the lines that liar check prints.
func TestImportReportsWhatValidateWould(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, stderr, code := runIn(t, dir, "import", filepath.Join(specs, "bad-example.yaml"))
	if code != 0 {
		t.Fatalf("liar import: exit %d\n%s", code, stderr)
	}
	_, validate, code := run(t, "check", filepath.Join(dir, "liar.jsonnet"))
	checkExit3(t, code, true)
	if !strings.Contains(stderr, validate) {
		t.Errorf("liar import printed:\n%s\nwant it to include what liar check prints:\n%s", stderr, validate)
	}
	if !strings.Contains(stderr, "liar import: liar check reports 1 problem in what was written; see above\n") {
		t.Errorf("liar import does not count the problem:\n%s", stderr)
	}
}

func TestRoutesFlags(t *testing.T) {
	router := testutil.Root(t, "testdata/routers/extvar.jsonnet")
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"--var after the file", []string{router, "--var", "env=dev"}, 0},
		{"--timeout and --clock before it", []string{"--timeout", "5s", "--clock", "start", "--var", "env=dev", router}, 0},
		{"--json before the file", []string{"--json", "--var", "env=dev", router}, 0},
		{"two files", []string{router, router}, 2},
		{"a serve flag", []string{"--port", "0", router}, 2},
		{"-h", []string{"-h"}, 0},
	}
	for _, cmd := range []string{"routes", "check"} {
		for _, tt := range tests {
			t.Run(cmd+" "+tt.name, func(t *testing.T) {
				if _, stderr, code := run(t, append([]string{cmd}, tt.args...)...); code != tt.wantCode {
					t.Fatalf("exit %d, want %d\n%s", code, tt.wantCode, stderr)
				}
			})
		}
	}
}

// TestMCPRoutesValidIsLiarCheck checks that the warnings and valid of the
// routes tool match liar check. The warnings are the same as the CLI prints
// with its prefix, and valid is true exactly when the CLI exits 0. The answer,
// without baseURL, is what liar check --json and liar routes --json print.
func TestMCPRoutesValidIsLiarCheck(t *testing.T) {
	for _, fixture := range []string{"clean", "misspelt", "dangling", "raises"} {
		t.Run(fixture, func(t *testing.T) {
			dir := importedPetstore(t, fixture)
			router := filepath.Join(dir, "liar.jsonnet")
			_, cli, cliCode := run(t, "check", router)

			s := startMCP(t, router, "-q")
			out, res := s.routes(t)
			if res.IsError {
				t.Fatalf("routes tool: isError for a router that loads")
			}
			if got := prefixed(out.Warnings); got != cli {
				t.Errorf("routes tool warnings, as the CLI prints them:\n%s\nliar check:\n%s", got, cli)
			}
			if out.Valid != (cliCode == 0) {
				t.Errorf("routes tool valid = %v, liar check exit %d", out.Valid, cliCode)
			}
			want, err := json.MarshalIndent(out.cli(), "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			for _, cmd := range []string{"check", "routes"} {
				stdout, stderr, code := run(t, cmd, router, "--json")
				if stdout != string(want)+"\n" || stderr != "" {
					t.Errorf("liar %s --json printed:\n%s\nstderr %q\nwant the routes tool's answer but baseURL:\n%s", cmd, stdout, stderr, want)
				}
				if wantCode := map[bool]int{true: cliCode, false: 0}[cmd == "check"]; code != wantCode {
					t.Errorf("liar %s --json: exit %d, want %d", cmd, code, wantCode)
				}
			}
		})
	}
}

// TestMCPRoutesValidFollowsAReload checks that the routes tool answers from the
// mock as it is now. A record fixed after the session started is no longer
// reported, because a serving mock reloads it.
func TestMCPRoutesValidFollowsAReload(t *testing.T) {
	dir := importedPetstore(t, "misspelt")
	s := startMCP(t, filepath.Join(dir, "liar.jsonnet"), "-q")
	out, _ := s.routes(t)
	if out.Valid || len(out.Warnings) != 3 {
		t.Fatalf("routes before the fix = valid %v, warnings %q, want the 3 misspelt fields", out.Valid, out.Warnings)
	}
	fixed := `[{ "id": 10, "name": "doggie", "photoUrls": [], "status": "sold" }]`
	pet := filepath.Join(dir, "data", "Pet.json")
	if err := os.WriteFile(pet, []byte(fixed), 0o644); err != nil {
		t.Fatal(err)
	}
	// Use a later mtime, so the watcher's (mtime, size) check sees the edit
	// however fast it was.
	testutil.Bump(t, pet)
	// The server looks at the files at most once every WatchInterval. The fix
	// is therefore in the first answer after that, so ask until the answer
	// changes.
	testutil.WaitFor(t, func() bool {
		out, _ = s.routes(t)
		return len(out.Warnings) != 3
	}, 5*time.Second, func() string { return fmt.Sprintf("warnings = %q, still those before the fix", out.Warnings) })
	if !out.Valid || len(out.Warnings) != 0 {
		t.Errorf("routes after the fix = valid %v, warnings %q, want valid and no warnings", out.Valid, out.Warnings)
	}
	if !strings.Contains(s.stderr.String(), "liar: warning: data/Pet.json[0].staus: not a field of Pet\n") {
		t.Errorf("the serving mock did not print the warning at load:\n%s", s.stderr.String())
	}
}

// prefixed returns the warnings in the form the CLI prints them.
func prefixed(warnings []string) string {
	var b strings.Builder
	for _, w := range warnings {
		b.WriteString("liar: warning: " + w + "\n")
	}
	return b.String()
}
