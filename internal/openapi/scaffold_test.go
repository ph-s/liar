package openapi

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// liarMember matches a member that a built-in library exports. That is a hidden field at
// the top level, indented by two spaces.
var liarMember = regexp.MustCompile(`(?m)^  ([A-Za-z][A-Za-z0-9]*)\(?[^)\n]*\)?::`)

// definition matches a function that a generated file defines. That is a local function
// or a hidden member.
var definition = regexp.MustCompile(`(?m)^\s*(?:local\s+([A-Za-z][A-Za-z0-9]*)\s*\(|([A-Za-z][A-Za-z0-9]*)\([^)\n]*\)::)`)

// TestImportedFilesDefineNoMemberOfLiar checks that no file an import writes defines a
// function that a library of liar already has. An import writes what a person would write
// on top of liar's libraries. A function that duplicates a library function is a second
// way to do one thing, and an upgrade of the library would leave it behind. The names that
// the generated library once had for what liar/ now holds count as taken too. That
// generated library is no longer written at all.
func TestImportedFilesDefineNoMemberOfLiar(t *testing.T) {
	t.Parallel()
	taken := map[string]string{
		// The old names in lib/respond.libsonnet for what liar/ now holds, or for what a route writes inline.
		"collection": "api.index", "sorted": "api.sort", "find": "api.index", "answer": "http.answer",
		"empty": "http.empty", "fields": "the route's own fields", "kept": "the route's own proposed",
		"under": "the route's own parents", "typed": "the route's own parse", "location": "url.encode",
		"isJsonPatch": "the route's own Content-Type", "filled": "the route's own proposed",
		"sendable": "url.isHttp",
	}
	libs, err := filepath.Glob(testutil.Root(t, "internal/eval/liar/*.libsonnet"))
	if err != nil || len(libs) == 0 {
		t.Fatalf("no built-in libraries: %v", err)
	}
	for _, lib := range libs {
		raw, err := os.ReadFile(lib)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(lib), ".libsonnet")
		for _, m := range liarMember.FindAllStringSubmatch(string(raw), -1) {
			taken[m[1]] = name + "." + m[1]
		}
	}
	if taken["page"] != "api.page" || taken["answer"] != "http.answer" {
		t.Fatalf("read the wrong members from internal/eval/liar: page %q, answer %q", taken["page"], taken["answer"])
	}
	err = filepath.WalkDir(fixtures, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.Contains(filepath.ToSlash(path), "/want/") {
			return err
		}
		rel, _ := filepath.Rel(fixtures, path)
		if d.Name() == "respond.libsonnet" {
			t.Errorf("%s is written: what it held is liar/http.libsonnet's, or the route's own", rel)
		}
		if !strings.HasSuffix(path, "sonnet") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range definition.FindAllStringSubmatch(string(raw), -1) {
			name := m[1] + m[2]
			if have, ok := taken[name]; ok {
				t.Errorf("%s defines %s; liar has it as %s", rel, name, have)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestImportBudget holds the import of two specs to a budget of files and lines. The
// budget was set from what the import wrote when it stopped writing a library of its own.
// An import grows only by what a reviewer reads in the diff and accepts. A reviewer accepts
// the growth by raising the figure here.
func TestImportBudget(t *testing.T) {
	t.Parallel()
	budget := map[string]struct{ files, lines int }{
		"petstore3": {24, 1038},
		"orders":    {41, 1260},
	}
	for _, fixture := range slices.Sorted(maps.Keys(budget)) {
		files, lines := 0, 0
		err := filepath.WalkDir(filepath.Join(fixtures, fixture, "want"), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files++
			lines += strings.Count(string(raw), "\n")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if b := budget[fixture]; files > b.files || lines > b.lines {
			t.Errorf("%s imports as %d files and %d lines; its budget is %d and %d", fixture, files, lines, b.files, b.lines)
		}
	}
}
