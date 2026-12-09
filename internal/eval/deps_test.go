package eval

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// TestImportWatchTransitive proves that the watch set is the whole import tree,
// walked statically. A dataset assigned to a top-level local (which RouteTable
// never forces) and a library two imports deep both appear in it.
func TestImportWatchTransitive(t *testing.T) {
	t.Parallel()
	// ImportWatch() returns canonical paths (symlinks resolved), so the want
	// list must be built from the resolved dir. On macOS, t.TempDir() is under
	// /var, which is a symlink to /private/var.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	router := filepath.Join(dir, "liar.jsonnet")
	lib := filepath.Join(dir, "lib.libsonnet")
	data := filepath.Join(dir, "data.json")
	deep := filepath.Join(dir, "deep.libsonnet")

	testutil.WriteFile(t, data, `[{"id":1}]`)
	testutil.WriteFile(t, deep, `{ tag: "deep" }`)
	testutil.WriteFile(t, lib, `{ rows: import 'data.json', extra: import 'deep.libsonnet' }`)
	// The route table walk never references the dataset local. Its import is
	// still a string literal in the syntax tree, so the walk sees it.
	testutil.WriteFile(t, router, `
local all = import 'data.json';
local l = import 'lib.libsonnet';
{ '/rows': { GET: { body: l.rows } } }
`)

	v, err := New(Options{RouterPath: router})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	got := slices.Compact(slices.Sorted(slices.Values(v.ImportWatch(context.Background()))))

	want := []string{router, lib, data, deep}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("ImportWatch() = %v\nwant %v", got, want)
	}
}

// TestImportWatchIncludesExtFiles proves that an ExtFiles path is watched. The
// path is bound as an import expression, and the router does not import it.
func TestImportWatchIncludesExtFiles(t *testing.T) {
	t.Parallel()
	v, err := New(Options{
		RouterPath: testdataDir + "extcode.jsonnet",
		ExtCodes:   map[string]string{"config": "import @'" + testutil.Root(t, "testdata/extconfig/dev.jsonnet") + "'"},
		ExtFiles:   []string{testutil.Root(t, "testdata/extconfig/dev.jsonnet")},
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	got := v.ImportWatch(context.Background())
	if !slices.ContainsFunc(got, func(p string) bool {
		return strings.HasSuffix(filepath.ToSlash(p), "testdata/extconfig/dev.jsonnet")
	}) {
		t.Fatalf("ImportWatch() = %v, want the --var-file path", got)
	}
}

// TestImportWatchUnforcedMissingImport covers a missing file behind an import
// that the route table never forces. The router loads, and the walk watches the
// directory where the file would appear.
func TestImportWatchUnforcedMissingImport(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `
local data = import 'nope.json';
{ '/x': { GET: { body: { ok: true } } } }
`)
	v, err := New(Options{RouterPath: router})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	// The router itself loads fine, because RouteTable never forces the
	// dataset.
	if _, err := v.RouteTable(context.Background()); err != nil {
		t.Fatalf("RouteTable() failed, expected the missing import to stay lazy: %v", err)
	}
	got := slices.Compact(slices.Sorted(slices.Values(v.ImportWatch(context.Background()))))
	if want := []string{dir, router}; !slices.Equal(got, want) {
		t.Fatalf("ImportWatch() = %v\nwant %v", got, want)
	}
}

// TestCallTraceCaptures proves that std.trace output can be redirected away from
// the process stderr and read back. This is the mechanism behind the trace panel
// of -v.
func TestCallTraceCaptures(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `{ '/t': { GET: function(req) { body: std.trace('hit /t', { ok: true }) } } }`)

	v, err := New(Options{RouterPath: router})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	var buf strings.Builder
	if _, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/t", Method: "GET", Req: Request{Method: "GET"}, Trace: &buf}); err != nil {
		t.Fatalf("EvaluateRoute(): %v", err)
	}
	if !strings.Contains(buf.String(), "hit /t") {
		t.Fatalf("trace buffer = %q, want it to contain the std.trace message", buf.String())
	}

	// The trace belongs to the call. A later evaluation without a trace must not
	// write into buf.
	buf.Reset()
	if _, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/t", Method: "GET", Req: Request{Method: "GET"}}); err != nil {
		t.Fatalf("EvaluateRoute(): %v", err)
	}
	if buf.String() != "" {
		t.Fatalf("trace buffer = %q after a call without a trace, want empty", buf.String())
	}
}

// TestImportWatchSkipsBuiltins proves that ImportWatch leaves out a liar/
// import. The binary contains it, so it can never change, and it must not go to
// the watcher. A real import beside it still goes to the watcher.
func TestImportWatchSkipsBuiltins(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	router := filepath.Join(dir, "liar.jsonnet")
	lib := filepath.Join(dir, "lib.libsonnet")
	testutil.WriteFile(t, lib, `{ tag: "lib" }`)
	testutil.WriteFile(t, router, `
local errors = import 'liar/errors.libsonnet';
local l = import 'lib.libsonnet';
{ '/x': { GET: { body: [errors, l] } } }
`)

	v, err := New(Options{RouterPath: router})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	got := slices.Compact(slices.Sorted(slices.Values(v.ImportWatch(context.Background()))))
	want := []string{router, lib}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("ImportWatch() = %v\nwant %v", got, want)
	}
}

// TestImportWatchDoesNotParseJSON proves that ImportWatch reports a .json file
// as a dependency and never parses it. JSON cannot import anything, and a
// dataset's documents are too large to parse as Jsonnet just to learn that. The
// test file is Jsonnet that imports a file beside it. Had it been parsed, that
// file would be in the set.
func TestImportWatchDoesNotParseJSON(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "documents", "rows.json")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, doc, `import 'trap.libsonnet'`)
	trap := filepath.Join(dir, "documents", "trap.libsonnet")
	testutil.WriteFile(t, trap, `{}`)
	lib := filepath.Join(dir, "lib.libsonnet")
	testutil.WriteFile(t, lib, `{ tag: 'lib' }`)
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `local rows = import 'documents/rows.json'; local lib = import 'lib.libsonnet'; { '/x': { GET: { body: 1 } } }`)

	v, err := New(Options{RouterPath: router})
	if err != nil {
		t.Fatal(err)
	}
	got := v.ImportWatch(context.Background())
	for _, want := range []string{router, lib, doc} {
		if !slices.Contains(got, want) {
			t.Errorf("ImportWatch() = %v, want it to include %s", got, want)
		}
	}
	if slices.Contains(got, trap) {
		t.Errorf("ImportWatch() = %v, want the .json file unparsed, so not %s", got, trap)
	}
}

// TestImportWatch covers the watch set of a tree with a hole in it. The set
// holds every existing file that the parsable files name. For each named file
// that does not exist, it holds the nearest directory above it that does exist.
// A built-in is not on disk. The watcher does not look inside a JSON file or the
// text of an importstr. A file that does not parse is watched for itself.
func TestImportWatch(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(rel string) string { return filepath.Join(dir, rel) }
	testutil.WriteFile(t, at("liar.jsonnet"), `
local api = import 'liar/api.libsonnet';
local data = import 'data/rows.json';
local a = import 'lib/a.libsonnet';
local broken = import 'lib/broken.libsonnet';
local text = importstr 'text/hello.txt';
local gone = import 'missing/deeper/x.libsonnet';
{ '/x': { GET: { body: [data, a, text, gone] } } }
`)
	testutil.WriteFile(t, at("data/rows.json"), `[{"note": "import 'not/looked/into.libsonnet'"}]`)
	testutil.WriteFile(t, at("lib/a.libsonnet"), `{ b: import 'b.libsonnet', c: importbin '../bin/c.bin' }`)
	testutil.WriteFile(t, at("lib/broken.libsonnet"), `{ import 'never/read.libsonnet' `)
	testutil.WriteFile(t, at("text/hello.txt"), `import 'not/code.libsonnet'`)
	testutil.WriteFile(t, at("vars.libsonnet"), `import 'vars/missing.libsonnet'`)

	v, err := New(Options{RouterPath: at("liar.jsonnet"), ExtFiles: []string{at("vars.libsonnet")}})
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Compact(slices.Sorted(slices.Values(v.ImportWatch(context.Background()))))
	want := []string{
		at("liar.jsonnet"), at("vars.libsonnet"),
		at("data/rows.json"), at("lib/a.libsonnet"), at("lib/broken.libsonnet"), at("text/hello.txt"),
		at("lib"), // where lib/b.libsonnet would appear
		dir,       // where bin/, missing/ and vars/ would
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("ImportWatch() = %v\nwant %v", got, want)
	}

	t.Run("a router that does not parse is its roots", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		router := filepath.Join(dir, "liar.jsonnet")
		testutil.WriteFile(t, router, `{ '/x': import 'lib/x.libsonnet' `)
		v, err := New(Options{RouterPath: router})
		if err != nil {
			t.Fatal(err)
		}
		if got := v.ImportWatch(context.Background()); !slices.Equal(got, v.WatchRoots()) {
			t.Fatalf("ImportWatch() = %v, want the roots %v", got, v.WatchRoots())
		}
	})
}

// TestImportWatchThroughSymlinks holds the walk to how go-jsonnet resolves an
// import. A file reached through a symlink resolves its relative imports from
// the link's directory, not the target's. Each path is recorded canonical, so
// the router reached again as an import is the same entry as the root.
func TestImportWatchThroughSymlinks(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(rel string) string { return filepath.Join(dir, rel) }
	testutil.WriteFile(t, at("real/lib.libsonnet"), `import 'b.libsonnet'`)
	testutil.WriteFile(t, at("b.libsonnet"), `{}`)
	testutil.WriteFile(t, at("liar.jsonnet"), `local l = import 'link.libsonnet'; local again = import 'alias.jsonnet'; { '/x': { GET: { body: l } } }`)
	for link, target := range map[string]string{"link.libsonnet": "real/lib.libsonnet", "alias.jsonnet": "liar.jsonnet"} {
		if err := os.Symlink(at(target), at(link)); err != nil {
			t.Skipf("symlink: %v", err)
		}
	}
	v, err := New(Options{RouterPath: at("liar.jsonnet")})
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Compact(slices.Sorted(slices.Values(v.ImportWatch(context.Background()))))
	want := []string{at("b.libsonnet"), at("liar.jsonnet"), at("real/lib.libsonnet")}
	if !slices.Equal(got, want) {
		t.Fatalf("ImportWatch() = %v\nwant %v", got, want)
	}
}
