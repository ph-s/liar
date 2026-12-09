package examples

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryExampleHasAPurposeAndEveryPurposeAnExample(t *testing.T) {
	t.Parallel()
	names := Names()
	if len(names) == 0 {
		t.Fatal("no examples embedded")
	}
	seen := map[string]bool{}
	for _, n := range names {
		seen[n] = true
		if Purpose(n) == "" {
			t.Errorf("example %q has no purpose in the purposes table", n)
		}
	}
	for n := range purposes {
		if !seen[n] {
			t.Errorf("purposes names %q, which is not an embedded example", n)
		}
	}
}

func TestNamesMatchDirectoriesOnDisk(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []string
	for _, e := range entries {
		if e.IsDir() {
			onDisk = append(onDisk, e.Name())
		}
	}
	if got, want := strings.Join(Names(), " "), strings.Join(onDisk, " "); got != want {
		t.Errorf("Names() = %s\non disk:  %s", got, want)
	}
}

// TestFilesMatchDisk checks each embedded example against the files beside this
// test, byte for byte. A file that go:embed silently skips, such as a name that
// starts with "." or "_", then shows up as missing. Otherwise it would show up
// as an example that does not load once copied.
func TestFilesMatchDisk(t *testing.T) {
	t.Parallel()
	for _, name := range Names() {
		t.Run(name, func(t *testing.T) {
			got, err := Files(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := got["liar.jsonnet"]; !ok {
				t.Error("no liar.jsonnet")
			}
			want := map[string][]byte{}
			err = filepath.WalkDir(name, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(name, path)
				want[filepath.ToSlash(rel)] = b
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			for p, w := range want {
				if g, ok := got[p]; !ok {
					t.Errorf("%s is on disk but not embedded", p)
				} else if !bytes.Equal(g, w) {
					t.Errorf("%s differs from the file on disk", p)
				}
			}
			for p := range got {
				if _, ok := want[p]; !ok {
					t.Errorf("%s is embedded but not on disk", p)
				}
			}
		})
	}
}

func TestFilesUnknownNameListsWhatExists(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
	}{
		{"nope"},
		{""},
		{"examples.go"},
		{"minimal/data"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Files(tt.name)
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), "minimal, proxy") {
				t.Errorf("error does not list the examples: %v", err)
			}
		})
	}
}
