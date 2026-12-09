package main

import (
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// layoutEntry returns how liar import --help names a file that an import wrote: by a line of
// its list. ok is false for a file that has no form there. Such a file is a new kind of file,
// which the help, and every page that lists what an import writes, must then list.
func layoutEntry(file string) (help string, ok bool) {
	dir, base := path.Split(file)
	switch {
	case file == "liar.jsonnet":
		return file, true
	case dir == "routes/" && strings.HasSuffix(base, ".jsonnet"):
		return "routes/<resource>.jsonnet", true
	case dir == "data/" && strings.HasSuffix(base, ".json"):
		return "data/<Model>.json", true
	case dir == "model/" && strings.HasSuffix(base, ".libsonnet"):
		return "model/<Model>.libsonnet", true
	case dir == "schema/" && strings.HasSuffix(base, ".json"):
		return "schema/<Model>.json", true
	case dir == "lib/":
		return file, true
	case dir == "tests/" && strings.HasSuffix(base, ".seed.json"):
		return "tests/<resource>.seed.json", true
	case dir == "tests/" && strings.HasSuffix(base, ".example.json"):
		return "tests/<resource>.example.json", true
	}
	return "", false
}

// helpLayout returns the files that liar import --help lists, as the first word of each line.
// The list starts after the sentence that opens it and ends at the next blank line.
func helpLayout(t *testing.T, help string) map[string]bool {
	t.Helper()
	_, rest, found := strings.Cut(help, "created if it does not exist:\n\n")
	if !found {
		t.Fatalf("liar import --help has no list of files:\n%s", help)
	}
	list, _, _ := strings.Cut(rest, "\n\n")
	listed := map[string]bool{}
	for line := range strings.SplitSeq(list, "\n") {
		listed[strings.Fields(line)[0]] = true
	}
	return listed
}

// TestImportLayoutIsListed checks the list of files in liar import --help against what the
// import writes. It runs over every fixture with a golden mock, and the one with request
// examples. Each kind of file that an import writes must be listed, and the help may list no
// file that no import writes. The kinds, in the help's words, go to testdata/import-layout.txt,
// one per line, for a page that lists them too.
func TestImportLayoutIsListed(t *testing.T) {
	t.Parallel()
	wants, err := filepath.Glob(filepath.Join(specs, "*", "want"))
	if err != nil || len(wants) == 0 {
		t.Fatalf("no fixtures with a golden mock: %v", err)
	}
	fixtures := []string{"request-examples"}
	for _, want := range wants {
		fixtures = append(fixtures, filepath.Base(filepath.Dir(want)))
	}

	written := map[string]bool{} // the help's form of each kind of file
	for _, fixture := range fixtures {
		matches, err := filepath.Glob(filepath.Join(specs, fixture, "openapi.*"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("%s: want one spec, got %v (%v)", fixture, matches, err)
		}
		dir := t.TempDir()
		if _, stderr, code := runIn(t, dir, "import", must(filepath.Abs(matches[0]))); code != 0 {
			t.Fatalf("%s: exit %d\n%s", fixture, code, stderr)
		}
		err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel := filepath.ToSlash(must(filepath.Rel(dir, p)))
			help, ok := layoutEntry(rel)
			if !ok {
				t.Errorf("%s: the import wrote %s, a kind of file the help does not list", fixture, rel)
				return nil
			}
			written[help] = true
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	stdout, stderr, code := runIn(t, t.TempDir(), "import", "--help")
	if code != 0 {
		t.Fatalf("liar import --help: exit %d\n%s", code, stderr)
	}
	listed := helpLayout(t, stdout)
	kinds := slices.Sorted(maps.Keys(written))
	for _, help := range kinds {
		if !listed[help] {
			t.Errorf("liar import --help does not list %s", help)
		}
	}
	for _, help := range slices.Sorted(maps.Keys(listed)) {
		if !written[help] {
			t.Errorf("liar import --help lists %s, which no fixture's import writes", help)
		}
	}
	golden(t, filepath.Join("testdata", "import-layout.txt"), strings.Join(kinds, "\n")+"\n")
}
