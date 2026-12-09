package main

import (
	"cmp"
	"maps"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ph-s/liar/examples"
	"github.com/ph-s/liar/internal/buildinfo"
	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
	"github.com/ph-s/liar/skill"
)

// TestInitAndExport checks what liar init and liar export write, and where. Each case is a
// whole command line, run in an empty folder or in one that holds the before files.
func TestInitAndExport(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		before     map[string]string // files in the folder before the command runs
		args       []string
		runs       int // how many times to run it; 0 means once
		wantCode   int
		wantOut    []string // each must appear on stdout
		wantStderr []string // each must appear on stderr
		// What the folder holds afterwards: the before files, plus these. The before
		// files stay as they were unless an export overwrites them.
		wantExample    string
		wantExampleAt  string // the folder the example lands in, "" for the one the command runs in
		wantSkillAt    string
		wantBuiltinsAt string
	}{
		{
			name:    "no name lists every example with its purpose",
			args:    []string{"init"},
			wantOut: []string{"minimal         the whole convention in one file", "validate        ", "liar init <example> [dir]"},
		},
		{
			name:        "a name copies the example",
			args:        []string{"init", "minimal"},
			wantOut:     []string{"liar.jsonnet\n", filepath.Join("data", "users.json") + "\n"},
			wantExample: "minimal",
		},
		{
			name:          "a folder after the name is created and written into",
			args:          []string{"init", "minimal", "mocks/users"},
			wantOut:       []string{"liar.jsonnet\n"},
			wantExample:   "minimal",
			wantExampleAt: "mocks/users",
		},
		{
			name:          "an existing folder after the name is written into",
			before:        map[string]string{"mock/README.md": "mine"},
			args:          []string{"init", "static", "mock"},
			wantExample:   "static",
			wantExampleAt: "mock",
		},
		{
			name:        "a folder with unrelated files is fine",
			before:      map[string]string{"README.md": "mine", "data/other.json": "{}"},
			args:        []string{"init", "minimal"},
			wantExample: "minimal",
		},
		{
			name:       "an existing file refuses everything and names each conflict",
			before:     map[string]string{"liar.jsonnet": "mine", "data/users.json": "[]"},
			args:       []string{"init", "minimal"},
			wantCode:   1,
			wantStderr: []string{"nothing was written", "  liar.jsonnet\n", "  " + filepath.Join("data", "users.json") + "\n"},
		},
		{
			name:        "a second run of the same example refuses",
			args:        []string{"init", "static"},
			runs:        2,
			wantCode:    1,
			wantStderr:  []string{"  liar.jsonnet\n"},
			wantExample: "static",
		},
		{
			name:       "an unknown name lists what exists",
			args:       []string{"init", "nope"},
			wantCode:   2,
			wantStderr: []string{`unknown example "nope"`, "minimal, proxy"},
		},
		{
			name:       "three arguments are a usage error",
			args:       []string{"init", "minimal", "a", "b"},
			wantCode:   2,
			wantStderr: []string{"takes an example and at most one folder"},
		},
		{
			name:        "export skill writes the default folder",
			args:        []string{"export", "skill"},
			wantOut:     []string{filepath.Join(".agents", "skills", "liar", "VERSION")},
			wantStderr:  []string{"Claude Code reads skills from .claude/skills", "liar export skill .claude/skills/liar"},
			wantSkillAt: ".agents/skills/liar",
		},
		{
			name:        "export skill <dir> writes that folder",
			args:        []string{"export", "skill", "tools/skills/liar"},
			wantOut:     []string{filepath.Join("tools", "skills", "liar", "SKILL.md")},
			wantSkillAt: "tools/skills/liar",
		},
		{
			name:        "export skill again replaces the copy",
			before:      map[string]string{".agents/skills/liar/SKILL.md": "stale"},
			args:        []string{"export", "skill"},
			wantSkillAt: ".agents/skills/liar",
		},
		{
			name:           "export libs writes the libraries and their stamp into .liar/lib",
			args:           []string{"export", "libs"},
			wantOut:        []string{filepath.Join(".liar", "lib", "liar", "api.libsonnet") + "\n", filepath.Join(".liar", "lib", "liar", "VERSION") + "\n"},
			wantBuiltinsAt: ".liar/lib",
		},
		{
			name:           "export libs <dir> writes into that folder",
			args:           []string{"export", "libs", "vendor/jsonnet"},
			wantBuiltinsAt: "vendor/jsonnet",
		},
		{
			name:           "export libs again replaces a stale copy",
			before:         map[string]string{".liar/lib/liar/api.libsonnet": "stale", ".liar/lib/liar/VERSION": "v0.0.0-old\n"},
			args:           []string{"export", "libs"},
			wantBuiltinsAt: ".liar/lib",
		},
		{
			name:       "export with nothing named is a usage error",
			args:       []string{"export"},
			wantCode:   2,
			wantStderr: []string{"liar export: names what to export: skill or libs"},
		},
		{
			name:       "export of something else is a usage error",
			args:       []string{"export", "builtins"},
			wantCode:   2,
			wantStderr: []string{`liar export: unknown export "builtins"; it exports skill or libs`},
		},
		{
			name:       "export skill with two folders is a usage error",
			args:       []string{"export", "skill", "a", "b"},
			wantCode:   2,
			wantStderr: []string{"liar export skill: takes at most one folder, got 2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for p, content := range tt.before {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), content)
			}
			var stdout, stderr string
			var code int
			for range max(tt.runs, 1) {
				stdout, stderr, code = runIn(t, dir, tt.args...)
			}
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\nstderr:\n%s", code, tt.wantCode, stderr)
			}
			for _, w := range tt.wantOut {
				if !strings.Contains(stdout, w) {
					t.Errorf("stdout lacks %q:\n%s", w, stdout)
				}
			}
			for _, w := range tt.wantStderr {
				if !strings.Contains(stderr, w) {
					t.Errorf("stderr lacks %q:\n%s", w, stderr)
				}
			}

			want := map[string]string{}
			maps.Copy(want, tt.before)
			if tt.wantExample != "" {
				files, err := examples.Files(tt.wantExample)
				if err != nil {
					t.Fatal(err)
				}
				for p, b := range files {
					want[path.Join(cmp.Or(tt.wantExampleAt, "."), p)] = string(b)
				}
			}
			if tt.wantSkillAt != "" {
				want[tt.wantSkillAt+"/SKILL.md"] = skill.Text
				want[tt.wantSkillAt+"/VERSION"] = buildinfo.Version() + "\n"
				for _, topic := range skill.Topics() {
					text, err := skill.Topic(topic)
					if err != nil {
						t.Fatal(err)
					}
					want[tt.wantSkillAt+"/reference/"+topic+".md"] = text
				}
			}
			if tt.wantBuiltinsAt != "" {
				for p, b := range eval.BuiltinFiles() {
					want[tt.wantBuiltinsAt+"/"+p] = string(b)
				}
				want[tt.wantBuiltinsAt+"/liar/VERSION"] = eval.BuiltinStamp(buildinfo.Version())
			}
			testutil.AssertTree(t, dir, want)
		})
	}
}

// TestExportLibsIsCurrentForCheck checks that what liar export libs writes is a current copy,
// as far as a load can tell. liar check beside it has nothing to say until the stamp goes
// stale.
func TestExportLibsIsCurrentForCheck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "minimal"}, {"export", "libs"}} {
		if _, stderr, code := runIn(t, dir, args...); code != 0 {
			t.Fatalf("liar %v: exit %d\n%s", args, code, stderr)
		}
	}
	router := filepath.Join(dir, "liar.jsonnet")
	if _, stderr, code := run(t, "check", router); code != 0 {
		t.Fatalf("liar check beside a fresh copy: exit %d\n%s", code, stderr)
	}
	testutil.WriteFile(t, filepath.Join(dir, ".liar", "lib", "liar", "VERSION"), "v0.0.0-old\nsha256:00\n")
	_, stderr, code := run(t, "check", router)
	if code != 3 || !strings.Contains(stderr, "liar: warning: .liar/lib/liar/VERSION: the built-in libraries beside it are not the ones this liar serves") || !strings.Contains(stderr, "run `liar export libs` again") {
		t.Errorf("liar check beside a stale copy: exit %d, want 3 and the warning:\n%s", code, stderr)
	}
}

// TestInitExamplesServeAsInTheRepo copies each example into an empty folder. It checks that the
// route table of the copy is the same as the one that the copy in the repository loads to. So
// what init writes is a mock that works where it lands.
func TestInitExamplesServeAsInTheRepo(t *testing.T) {
	t.Parallel()
	// The proxy example needs the address of its front end. Every other example ignores it.
	extra := []string{"--var", "frontend=http://127.0.0.1:9"}
	for _, name := range examples.Names() {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if _, initErr, code := runIn(t, dir, "init", name); code != 0 {
				t.Fatalf("liar init %s: exit %d\n%s", name, code, initErr)
			}
			want, errb, code := run(t, append([]string{"routes", filepath.Join("..", "..", "examples", name, "liar.jsonnet")}, extra...)...)
			if code != 0 {
				t.Fatalf("the repo's %s: exit %d\n%s", name, code, errb)
			}
			got, errb, code := run(t, append([]string{"routes", filepath.Join(dir, "liar.jsonnet")}, extra...)...)
			if code != 0 {
				t.Fatalf("the copied %s: exit %d\n%s", name, code, errb)
			}
			if got != want {
				t.Errorf("route table of the copy:\n%s\nof the repo's:\n%s", got, want)
			}
		})
	}
}

// TestExportSkillSaysWhereClaudeCodeLooksOnlyForTheDefault checks the note about where Claude
// Code looks. The default folder is liar's guess at where an agent looks, so writing there
// says where Claude Code looks instead. A folder that the user named needs no such note,
// because the user chose it.
func TestExportSkillSaysWhereClaudeCodeLooksOnlyForTheDefault(t *testing.T) {
	t.Parallel()
	_, stderr, code := runIn(t, t.TempDir(), "export", "skill", ".claude/skills/liar")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q; want exit 0 and nothing said about a folder the user named", code, stderr)
	}
}
