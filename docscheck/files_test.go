package docscheck

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the tables in docs/reference/commands.md and docs/reference/router.md from the files liar's tests write")

// repo returns the path of rel, a slash-separated path from the repository's root, from this
// package's folder, where go test runs.
func repo(rel string) string { return filepath.Join("..", filepath.FromSlash(rel)) }

// read returns the file at path as text, failing the test if it cannot.
func read(tb testing.TB, path string) string {
	tb.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return string(b)
}

// holdPage compares the page at path, which held was before its tables were filled, with got,
// which has them filled. Under -update it writes got instead.
func holdPage(t *testing.T, path, was, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if got != was {
		t.Errorf("a generated table in %s is out of date; run go test ./docscheck -update and review the diff", path)
	}
}
