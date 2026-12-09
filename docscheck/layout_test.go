package docscheck

import (
	"regexp"
	"strings"
	"testing"
)

const frameworkPage = "docs/reference/framework.md"

// importLayout is the file liar's TestImportLayoutIsListed writes: each kind of file an import
// writes, as liar import --help names it, one per line.
const importLayout = "cmd/liar/testdata/import-layout.txt"

// libFile matches the name of a lib/ file that a page writes in backticks.
var libFile = regexp.MustCompile("`(lib/[^`]+)`")

// docsForm returns how the layout table of the docs names a kind of file, given as liar import
// --help names it. ok is false for a kind the table has no form for: a new kind of file, which
// the table and this mapping must then list.
func docsForm(help string) (form string, ok bool) {
	switch {
	case help == "liar.jsonnet":
		return "`liar.jsonnet`", true
	case help == "routes/<resource>.jsonnet":
		return "`routes/`", true
	case help == "data/<Model>.json":
		return "`data/`", true
	case help == "model/<Model>.libsonnet":
		return "`model/`", true
	case help == "schema/<Model>.json":
		return "`schema/`", true
	case strings.HasPrefix(help, "lib/"):
		return "`" + help + "`", true
	case help == "tests/<resource>.seed.json":
		return "`.seed.json`", true
	case help == "tests/<resource>.example.json":
		return "`.example.json`", true
	}
	return "", false
}

// layoutTable returns the table under "The layout" in the framework page.
func layoutTable(t *testing.T) string {
	t.Helper()
	page := read(t, repo(frameworkPage))
	_, rest, found := strings.Cut(page, "\n| path | holds | written by |\n")
	if !found {
		t.Fatalf("%s has no layout table", frameworkPage)
	}
	table, _, _ := strings.Cut(rest, "\n\n")
	return table
}

// TestImportLayoutIsListed holds the layout table of the framework page to what liar import
// writes. Each kind of file an import writes must be named in the table, and the table may name
// no file of lib/ that no import writes.
func TestImportLayoutIsListed(t *testing.T) {
	t.Parallel()
	kinds := strings.Fields(read(t, repo(importLayout)))
	if len(kinds) == 0 {
		t.Fatalf("%s lists nothing; run go test ./cmd/liar -update in liar", importLayout)
	}
	table := layoutTable(t)
	written := map[string]bool{}
	for _, help := range kinds {
		written[help] = true
		form, ok := docsForm(help)
		if !ok {
			t.Errorf("liar import writes %s, a kind of file this test has no form for in the docs' table; add one to docsForm and a row to %s", help, frameworkPage)
			continue
		}
		if !strings.Contains(table, form) {
			t.Errorf("%s's layout table does not name %s", frameworkPage, form)
		}
	}
	for _, m := range libFile.FindAllStringSubmatch(table, -1) {
		if !written[m[1]] {
			t.Errorf("%s's layout table names %s, which no import writes", frameworkPage, m[1])
		}
	}
}
