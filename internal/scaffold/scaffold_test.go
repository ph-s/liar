package scaffold

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
	"github.com/ph-s/liar/skill"
)

func TestWrite(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		before      map[string]string // files in the folder before Write runs
		files       map[string][]byte
		wantExists  []string          // *ExistsError.Paths, slash-separated; nil for success
		wantTree    map[string]string // the folder afterwards
		wantOutLine []string          // stdout, one path per line, in order
	}{
		{
			name:  "files are written under their folders and named in order",
			files: map[string][]byte{"liar.jsonnet": []byte("r"), "data/users.json": []byte("[]"), "lib/api.libsonnet": []byte("l")},
			wantTree: map[string]string{
				"liar.jsonnet":      "r",
				"data/users.json":   "[]",
				"lib/api.libsonnet": "l",
			},
			wantOutLine: []string{filepath.Join("data", "users.json"), "liar.jsonnet", filepath.Join("lib", "api.libsonnet")},
		},
		{
			name:        "unrelated files in the folder are left as they are",
			before:      map[string]string{"README.md": "mine", "data/other.json": "{}"},
			files:       map[string][]byte{"liar.jsonnet": []byte("r")},
			wantTree:    map[string]string{"README.md": "mine", "data/other.json": "{}", "liar.jsonnet": "r"},
			wantOutLine: []string{"liar.jsonnet"},
		},
		{
			name:       "an existing file refuses everything and names each conflict",
			before:     map[string]string{"liar.jsonnet": "mine", "data/users.json": "[]"},
			files:      map[string][]byte{"liar.jsonnet": []byte("r"), "data/users.json": []byte("[1]"), "lib/api.libsonnet": []byte("l")},
			wantExists: []string{filepath.Join("data", "users.json"), "liar.jsonnet"},
			wantTree:   map[string]string{"liar.jsonnet": "mine", "data/users.json": "[]"},
		},
		{
			name:       "one conflict among several writes none of them",
			before:     map[string]string{"z.jsonnet": "mine"},
			files:      map[string][]byte{"a.jsonnet": []byte("a"), "z.jsonnet": []byte("z")},
			wantExists: []string{"z.jsonnet"},
			wantTree:   map[string]string{"z.jsonnet": "mine"},
		},
		{
			name:       "an empty file that exists is still a conflict",
			before:     map[string]string{"liar.jsonnet": ""},
			files:      map[string][]byte{"liar.jsonnet": []byte("r")},
			wantExists: []string{"liar.jsonnet"},
			wantTree:   map[string]string{"liar.jsonnet": ""},
		},
		{
			name:        "no files is not an error",
			wantTree:    map[string]string{},
			wantOutLine: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for p, c := range tt.before {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), c)
			}
			var out bytes.Buffer
			err := Write(dir, tt.files, &out)

			if tt.wantExists == nil {
				if err != nil {
					t.Fatalf("Write: %v", err)
				}
			} else {
				var ee *ExistsError
				if !errors.As(err, &ee) {
					t.Fatalf("Write error = %v (%T), want *ExistsError", err, err)
				}
				if !slices.Equal(ee.Paths, tt.wantExists) {
					t.Errorf("ExistsError.Paths = %q, want %q", ee.Paths, tt.wantExists)
				}
				if !strings.Contains(err.Error(), "nothing was written") {
					t.Errorf("error = %q, want it to say nothing was written", err)
				}
				if out.Len() != 0 {
					t.Errorf("a refusal named files on stdout:\n%s", out.String())
				}
			}
			var got []string
			if s := strings.TrimSuffix(out.String(), "\n"); s != "" {
				got = strings.Split(s, "\n")
			}
			if !slices.Equal(got, tt.wantOutLine) {
				t.Errorf("stdout = %q, want %q", got, tt.wantOutLine)
			}
			testutil.AssertTree(t, dir, tt.wantTree)
		})
	}
}

// TestWriteRefusesASymlinkAndDoesNotFollowIt checks that a symlink counts as a
// name that is taken, even one that leads nowhere. Write must not write through
// it to a file outside the folder.
func TestWriteRefusesASymlinkAndDoesNotFollowIt(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(outside, filepath.Join(dir, "liar.jsonnet")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	err := Write(dir, map[string][]byte{"liar.jsonnet": []byte("r")}, &bytes.Buffer{})
	if _, ok := errors.AsType[*ExistsError](err); !ok {
		t.Fatalf("Write error = %v, want *ExistsError", err)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Write created %s through the symlink (stat: %v)", outside, err)
	}
}

// TestReplace checks that Replace writes over what a previous import left, and
// leaves every other file.
func TestReplace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "liar.jsonnet"), "edited")
	testutil.WriteFile(t, filepath.Join(dir, "model", "Old.libsonnet"), "old")
	var out bytes.Buffer
	files := map[string][]byte{"liar.jsonnet": []byte("r"), "model/Pet.libsonnet": []byte("p")}
	if err := Replace(dir, files, &out); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"liar.jsonnet": "r", "model/Pet.libsonnet": "p", "model/Old.libsonnet": "old"}
	got := testutil.ReadTree(t, dir)
	if len(got) != len(want) {
		t.Errorf("tree has %d files, want %d", len(got), len(want))
	}
	for p, w := range want {
		if string(got[p]) != w {
			t.Errorf("%s holds %q, want %q", p, got[p], w)
		}
	}
	if out.String() != "liar.jsonnet\n"+filepath.Join("model", "Pet.libsonnet")+"\n" {
		t.Errorf("stdout = %q", out.String())
	}
}

// TestReplaceRefusesASymlink checks that Replace never writes through a symlink.
// It writes nothing when a symlink is in the way.
func TestReplaceRefusesASymlink(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(outside, filepath.Join(dir, "liar.jsonnet")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	files := map[string][]byte{"a.jsonnet": []byte("a"), "liar.jsonnet": []byte("r")}
	if err := Replace(dir, files, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "liar.jsonnet is not a regular file") {
		t.Fatalf("Replace error = %v, want one naming liar.jsonnet", err)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Replace created %s through the symlink (stat: %v)", outside, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.jsonnet")); err == nil {
		t.Errorf("Replace wrote a.jsonnet before refusing")
	}
}

func TestWriteSkill(t *testing.T) {
	t.Parallel()
	want := func(base string) map[string]string {
		m := map[string]string{
			base + "/SKILL.md": skill.Text,
			base + "/VERSION":  "v9.9.9\n",
		}
		for _, topic := range skill.Topics() {
			text, err := skill.Topic(topic)
			if err != nil {
				t.Fatal(err)
			}
			m[base+"/reference/"+topic+".md"] = text
		}
		return m
	}
	tests := []struct {
		name     string
		before   map[string]string
		skillDir func(dir string) string
		runs     int // 0 means once
		wantBase string
		// The folder afterwards, besides the skill: the files from before that
		// survive.
		wantExtra map[string]string
	}{
		{
			name:     "a relative folder is taken against dir",
			skillDir: func(string) string { return filepath.Join(".agents", "skills", "liar") },
			wantBase: ".agents/skills/liar",
		},
		{
			name:     "an absolute folder is used as it is",
			skillDir: func(dir string) string { return filepath.Join(dir, "elsewhere") },
			wantBase: "elsewhere",
		},
		{
			name:     "twice leaves one copy",
			skillDir: func(string) string { return "skill" },
			runs:     2,
			wantBase: "skill",
		},
		{
			name:      "an edited copy is overwritten",
			before:    map[string]string{"skill/SKILL.md": "edited", "skill/VERSION": "v0.0.1\n"},
			skillDir:  func(string) string { return "skill" },
			wantBase:  "skill",
			wantExtra: nil,
		},
		{
			name:      "a file it does not write is never deleted",
			before:    map[string]string{"skill/reference/retired.md": "an older binary wrote this", "skill/notes.txt": "mine"},
			skillDir:  func(string) string { return "skill" },
			wantBase:  "skill",
			wantExtra: map[string]string{"skill/reference/retired.md": "an older binary wrote this", "skill/notes.txt": "mine"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for p, c := range tt.before {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), c)
			}
			skillDir := tt.skillDir(dir)
			var out bytes.Buffer
			for range max(tt.runs, 1) {
				out.Reset()
				if err := WriteSkill(dir, skillDir, "v9.9.9", &out); err != nil {
					t.Fatalf("WriteSkill: %v", err)
				}
			}
			w := want(tt.wantBase)
			maps.Copy(w, tt.wantExtra)
			testutil.AssertTree(t, dir, w)

			// Every file is named on stdout as skillDir joins it.
			for _, f := range []string{"SKILL.md", "VERSION", filepath.Join("reference", "router.md")} {
				line := filepath.Join(skillDir, f)
				if !strings.Contains(out.String()+"\n", line+"\n") {
					t.Errorf("stdout does not name %s:\n%s", line, out.String())
				}
			}
		})
	}
}

// TestExportRefusesWhatIsNotAFile checks that WriteSkill and WriteBuiltins
// never write through a symbolic link at a file they own, which a cloned folder
// can hold to point at a file outside it, and that they write nothing once one
// path is refused. A linked folder is still written through: that is how one
// skill folder is shared between agents.
func TestExportRefusesWhatIsNotAFile(t *testing.T) {
	t.Parallel()
	skillTo := func(folder string) func(dir string) error {
		return func(dir string) error { return WriteSkill(dir, folder, "v9.9.9", &bytes.Buffer{}) }
	}
	libsTo := func(folder string) func(dir string) error {
		return func(dir string) error {
			libs := map[string][]byte{"liar/api.libsonnet": []byte("{}")}
			return WriteBuiltins(dir, folder, libs, "liar/VERSION", "stamp\n", &bytes.Buffer{})
		}
	}
	tests := []struct {
		name string
		// setup builds the folder: dir is the mock's, outside a folder beside it
		// that stands for the user's home. It returns the links it made.
		setup  func(t *testing.T, dir, outside string) []string
		export func(dir string) error
		// wantErr is the path the error names; "" means the export succeeds.
		wantErr string
		// wantTree is what the mock's folder holds afterwards, links left out.
		wantTree map[string]string
	}{
		{
			name: "a link at SKILL.md that points outside is refused",
			setup: func(t *testing.T, dir, outside string) []string {
				t.Helper()
				return link(t, filepath.Join(outside, ".bashrc"), filepath.Join(dir, ".agents", "skills", "liar", "SKILL.md"))
			},
			export:   skillTo(filepath.Join(".agents", "skills", "liar")),
			wantErr:  filepath.Join(".agents", "skills", "liar", "SKILL.md"),
			wantTree: map[string]string{},
		},
		{
			name: "a link at the libraries' stamp that points outside is refused",
			setup: func(t *testing.T, dir, outside string) []string {
				t.Helper()
				return link(t, filepath.Join(outside, ".bashrc"), filepath.Join(dir, "lib", "liar", "VERSION"))
			},
			export:   libsTo("lib"),
			wantErr:  filepath.Join("lib", "liar", "VERSION"),
			wantTree: map[string]string{},
		},
		{
			name: "a folder where a file is expected is refused",
			setup: func(t *testing.T, dir, _ string) []string {
				t.Helper()
				testutil.WriteFile(t, filepath.Join(dir, "skill", "SKILL.md", "kept"), "mine")
				return nil
			},
			export:   skillTo("skill"),
			wantErr:  filepath.Join("skill", "SKILL.md"),
			wantTree: map[string]string{"skill/SKILL.md/kept": "mine"},
		},
		{
			name: "a linked skill folder is written through",
			setup: func(t *testing.T, dir, _ string) []string {
				t.Helper()
				if err := os.MkdirAll(filepath.Join(dir, ".agents", "skills", "liar"), 0o755); err != nil {
					t.Fatal(err)
				}
				return link(t, filepath.Join("..", "..", ".agents", "skills", "liar"), filepath.Join(dir, ".claude", "skills", "liar"))
			},
			export: skillTo(filepath.Join(".claude", "skills", "liar")),
			wantTree: func() map[string]string {
				m := map[string]string{
					".agents/skills/liar/SKILL.md": skill.Text,
					".agents/skills/liar/VERSION":  "v9.9.9\n",
				}
				for _, topic := range skill.Topics() {
					text, err := skill.Topic(topic)
					if err != nil {
						t.Fatal(err)
					}
					m[".agents/skills/liar/reference/"+topic+".md"] = text
				}
				return m
			}(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir, outside := t.TempDir(), t.TempDir()
			testutil.WriteFile(t, filepath.Join(outside, ".bashrc"), "the user's own")
			links := tt.setup(t, dir, outside)

			err := tt.export(dir)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("export: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr+" is not a regular file")):
				t.Fatalf("export error = %v, want one naming %s", err, tt.wantErr)
			}
			testutil.AssertTree(t, outside, map[string]string{".bashrc": "the user's own"})
			// ReadTree reads through a link, so the links go before the tree is
			// read: what is left is what the export wrote.
			for _, l := range links {
				if err := os.Remove(l); err != nil {
					t.Fatal(err)
				}
			}
			testutil.AssertTree(t, dir, tt.wantTree)
		})
	}
}

// link makes a symbolic link at path that points at target, creating the
// folder it sits in, and returns path in a slice. It skips the test where
// symbolic links cannot be made.
func link(t *testing.T, target, path string) []string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	return []string{path}
}
