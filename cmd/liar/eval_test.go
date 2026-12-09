package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// runEvalCap runs liar eval with args and returns stdout, stderr and the exit code.
func runEvalCap(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	return run(t, append([]string{"eval"}, args...)...)
}

func TestEvalPrintsTheFileAsJSON(t *testing.T) {
	t.Parallel()
	out, stderr, code := runEvalCap(t, testutil.Root(t, "testdata/eval/greeting.jsonnet"), "--var", "who=world")
	if code != 0 {
		t.Fatalf("liar eval: exit %d\n%s", code, stderr)
	}
	var got struct{ Greeting string }
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if got.Greeting != "hello world" {
		t.Errorf("greeting = %q, want %q", got.Greeting, "hello world")
	}
}

func TestEvalBindsAFileAsAnExternalVariable(t *testing.T) {
	t.Parallel()
	out, stderr, code := runEvalCap(t, testutil.Root(t, "testdata/eval/reads-data.jsonnet"), "--var-file", "data="+testutil.Root(t, "testdata/eval/data.json"))
	if code != 0 {
		t.Fatalf("liar eval: exit %d\n%s", code, stderr)
	}
	if !strings.Contains(out, `"hello world"`) {
		t.Errorf("output = %s, want the value read from the file", out)
	}
}

// TestEvalStackLimit checks that Jsonnet's stack limit is a fixed rule and not a setting. Its
// 500 frames refuse a recursion 600 deep, and liar blames the input for it.
func TestEvalStackLimit(t *testing.T) {
	t.Parallel()
	file := testutil.Root(t, "testdata/eval/recurse.jsonnet")
	if _, stderr, code := runEvalCap(t, file); code != 3 || !strings.Contains(stderr, "max stack frames exceeded") {
		t.Fatalf("default stack: exit %d, stderr %q; want exit 3 naming the stack", code, stderr)
	}
}

// TestEvalVarFileErrorNamesTheFile checks that a --var-file that raises keeps its own path and
// line in the trace. liar binds the file as an import and does not read it into a string.
func TestEvalVarFileErrorNamesTheFile(t *testing.T) {
	t.Parallel()
	_, stderr, code := runEvalCap(t, testutil.Root(t, "testdata/eval/reads-data.jsonnet"), "--var-file", "data="+testutil.Root(t, "testdata/eval/raises.jsonnet"))
	if code != 3 || !strings.Contains(stderr, "this file raised") || !strings.Contains(stderr, "raises.jsonnet:") {
		t.Errorf("exit %d, stderr %q; want exit 3 and the trace naming raises.jsonnet and its line", code, stderr)
	}
}

// TestEvalVarKeepsCommas checks that --var takes a value as it is, with its commas. The flag is
// a StringArray, which never splits on commas. A StringSlice would split on them.
func TestEvalVarKeepsCommas(t *testing.T) {
	t.Parallel()
	out, stderr, code := runEvalCap(t, testutil.Root(t, "testdata/eval/greeting.jsonnet"), "--var", "who=http://x/?a=b,c")
	if code != 0 || !strings.Contains(out, `"hello http://x/?a=b,c"`) {
		t.Errorf("exit %d, stdout %s, stderr %s; want the value whole", code, out, stderr)
	}
}

// TestEvalRaisesVerbatim checks that the user gets Jsonnet's own error unreformatted, with its
// file and line.
func TestEvalRaisesVerbatim(t *testing.T) {
	t.Parallel()
	_, stderr, code := runEvalCap(t, testutil.Root(t, "testdata/eval/raises.jsonnet"))
	if code != 3 {
		t.Fatalf("exit code = %d, want 3", code)
	}
	if !strings.Contains(stderr, "this file raised") || !strings.Contains(stderr, "raises.jsonnet") {
		t.Errorf("stderr = %q, want the error and its file", stderr)
	}
}

// TestHintFollowsTheError checks the output after a Jsonnet error. If liar can say more about
// the error, eval and routes print the error as it was, then one hint line. After any other
// error they print nothing more.
func TestHintFollowsTheError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		cmd, file string
		hint      string // "" for no hint line
	}{
		{"eval", "testdata/hints/std-sortby.jsonnet", "liar: hint: std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet\n"},
		{"routes", "testdata/hints/std-sortby.jsonnet", "liar: hint: std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet\n"},
		{"eval", "testdata/hints/native-typo.jsonnet", "liar: hint: std.native('rand.pik') is not one of liar's natives, so it is null and calling it fails; nearest: rand.pick\n"},
		{"eval", "testdata/eval/raises.jsonnet", ""},
	}
	for _, tt := range tests {
		t.Run(tt.cmd+" "+tt.file, func(t *testing.T) {
			t.Parallel()
			file := testutil.Root(t, tt.file)
			_, stderr, code := run(t, tt.cmd, file)
			if code != 3 {
				t.Fatalf("exit %d, want 3:\n%s", code, stderr)
			}
			vm, err := eval.New(eval.Options{RouterPath: file})
			if err != nil {
				t.Fatal(err)
			}
			_, jsonnetErr := vm.EvaluateWith(context.Background(), nil)
			if tt.cmd == "routes" {
				_, jsonnetErr = vm.RouteTable(context.Background())
			}
			if want := jsonnetErr.Error() + "\n" + tt.hint; stderr != want {
				t.Errorf("stderr:\n%s\nwant the error untouched, then the hint:\n%s", stderr, want)
			}
		})
	}
}

// TestEvalTimeout checks that --timeout stops the evaluation and does not only give up on it.
// eval exits 4 and says so. This is different from exit 3, which gives the verbatim Jsonnet
// trace.
func TestEvalTimeout(t *testing.T) {
	forever := testutil.Root(t, "testdata/eval/forever.jsonnet")
	_, stderr, code := runEvalCap(t, forever, "--timeout", "20ms")
	if code != 4 {
		t.Fatalf("exit code = %d, want 4: stderr %q", code, stderr)
	}
	if !strings.Contains(stderr, "liar eval: "+forever+" did not finish within 20ms and was stopped") {
		t.Errorf("stderr = %q, want it to name the timeout", stderr)
	}
}

// TestMissingFileWording checks that a missing file is named for what each command takes it
// as: any file for eval, and a router for routes and serve.
func TestMissingFileWording(t *testing.T) {
	t.Parallel()
	missing := testutil.Root(t, "testdata/eval/does-not-exist.jsonnet")
	abs, err := filepath.Abs(missing)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		cmd  string
		want string
	}{
		{"eval", "liar eval: file to evaluate: " + abs + ": no such file\n"},
		{"routes", "liar routes: liar file: " + abs + ": no such file\n"},
	}
	for _, tt := range tests {
		t.Run(tt.cmd, func(t *testing.T) {
			_, stderr, code := run(t, tt.cmd, missing)
			if code != 3 || stderr != tt.want {
				t.Errorf("liar %s: exit %d, stderr %q; want exit 3 and %q", tt.cmd, code, stderr, tt.want)
			}
		})
	}
}

// TestEvalStore checks --store, which is the data that a route reads while serving. With it, a
// file can call a route that reads the data without a server. Without it, reading the data is
// an error that names the flag. liar evaluates the --store file before the file, and reports
// an error in it as the --store file's own. A --store file that is missing, raises an error
// or is not data exits 3.
func TestEvalStore(t *testing.T) {
	t.Parallel()
	probe := testutil.Root(t, "testdata/eval/stored-probe.jsonnet")
	data := testutil.Root(t, "testdata/eval/stored-data.json")

	out, stderr, code := runEvalCap(t, probe, "--store", data)
	if code != 0 {
		t.Fatalf("liar eval --store: exit %d\n%s", code, stderr)
	}
	want := `{"list":{"total":2,"limit":20,"offset":0,"items":[{"id":2,"name":"Tom","kind":"cat"},{"id":3,"name":"Kit","kind":"cat"}]},"one":{"id":2,"name":"Tom","kind":"cat"},"missing":404,"next":4}`
	if got := testutil.CanonicalJSON(t, []byte(out)); got != testutil.CanonicalJSON(t, []byte(want)) {
		t.Fatalf("output = %s\nwant %s", got, want)
	}

	tests := []struct {
		name     string
		args     []string
		wantCode int
		want     []string
	}{
		{"no --store", []string{probe}, 3, []string{"the written data exists only while serving, or under `liar eval --store`"}},
		{"a --store file that is not data", []string{probe, "--store", testutil.Root(t, "testdata/eval/stored-not-data.json")}, 3, []string{"liar eval: --store ", `collection "pets" must be an object mapping keys to records, got array`}},
		{"a --store file that raises", []string{probe, "--store", testutil.Root(t, "testdata/eval/raises.jsonnet")}, 3, []string{"this file raised", "raises.jsonnet:"}},
		{"a missing --store file", []string{probe, "--store", testutil.Root(t, "testdata/eval/does-not-exist.json")}, 3, []string{"liar eval: --store file: ", "no such file"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, code := runEvalCap(t, tt.args...)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d; stderr %q", code, tt.wantCode, stderr)
			}
			for _, w := range tt.want {
				if !strings.Contains(stderr, w) {
					t.Fatalf("stderr = %q, want it to contain %q", stderr, w)
				}
			}
		})
	}
}

// TestStrictLoadErrorHasItsHint checks that under --strict a router that does not load is the
// command's error. report prints it verbatim, then its hint, as every other path does.
func TestStrictLoadErrorHasItsHint(t *testing.T) {
	t.Parallel()
	file := testutil.Root(t, "testdata/hints/std-sortby.jsonnet")
	_, stderr, code := run(t, "serve", "--strict", "--port", "0", file)
	if code != 3 {
		t.Fatalf("exit %d, want 3:\n%s", code, stderr)
	}
	want := "\nliar: hint: std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet\n"
	if !strings.HasPrefix(stderr, "RUNTIME ERROR: Field does not exist: sortBy\n") || !strings.HasSuffix(stderr, want) {
		t.Errorf("stderr:\n%s\nwant the error, then the hint as its last line", stderr)
	}
}
