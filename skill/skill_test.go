package skill

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-jsonnet"
	"go.yaml.in/yaml/v3"

	"github.com/ph-s/liar/internal/eval"
)

// isMarker reports whether a line is one of the markers of systest/docs.sh. It
// uses the same rule as strip, written out again here so that a bug in strip
// cannot hide behind it.
func isMarker(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "<!-- liar:") && strings.HasSuffix(t, "-->")
}

// TestTextHasNoRunnerMarkers checks the shipped text, which is what an MCP
// client gets at initialize. A marker in it is the docs runner leaking into the
// product.
func TestTextHasNoRunnerMarkers(t *testing.T) {
	t.Parallel()
	if !strings.Contains(raw, "<!-- liar:") {
		t.Fatal("SKILL.md has no markers, so this test proves nothing; the blocks must stay executed")
	}
	for i, line := range strings.Split(Text, "\n") {
		if isMarker(line) {
			t.Errorf("Text line %d is a docs.sh marker: %q", i+1, line)
		}
	}
}

// TestTextKeepsEverySubstantiveLine checks that stripping removes only the
// markers. Every other line survives, in order. A strip that removed a
// neighbouring line fails here.
func TestTextKeepsEverySubstantiveLine(t *testing.T) {
	t.Parallel()
	substantive := func(s string) []string {
		var out []string
		for line := range strings.SplitSeq(s, "\n") {
			if isMarker(line) || strings.TrimSpace(line) == "" {
				continue
			}
			out = append(out, line)
		}
		return out
	}
	want, got := substantive(raw), substantive(Text)
	if len(want) != len(got) {
		t.Fatalf("Text has %d substantive lines, SKILL.md has %d", len(got), len(want))
	}
	for i := range want {
		if want[i] != got[i] {
			t.Errorf("line %d:\n  SKILL.md: %q\n  Text:     %q", i+1, want[i], got[i])
		}
	}
}

// TestTextKeepsWhatFollowsAMarker checks the lines that a marker introduces.
// A strip that removes too much takes these lines with the marker.
func TestTextKeepsWhatFollowsAMarker(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want string
	}{
		{"frontmatter opens the document", "---\nname: liar"},
		{"the block after liar:root", "**First, read `liar --help`.**"},
		{"the fence a liar:run introduces", "```sh\n$ liar eval sort.jsonnet"},
		{"the liar file a liar:write introduces", "```jsonnet\nlocal errors = import 'liar/errors.libsonnet';"},
		{"the fence a liar:serve introduces", "```sh\n$ liar serve\nliar: listening on 127.0.0.1:8080"},
		{"the heading after a liar:stop", "## Before you call it done"},
		{"the last block still ends the document", "is the error in your report liar's own text, unedited?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(Text, tt.want) {
				t.Errorf("Text does not contain %q", tt.want)
			}
		})
	}
}

// TestTextHasNoDoubleBlankLine checks that removing a marker from between two
// blank lines does not leave a gap that the file does not have.
func TestTextHasNoDoubleBlankLine(t *testing.T) {
	t.Parallel()
	lines := strings.Split(Text, "\n")
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" && strings.TrimSpace(lines[i-1]) == "" {
			t.Errorf("Text lines %d-%d are both blank", i, i+1)
		}
	}
}

// TestTopicsMatchReferenceFiles checks that Topics names the reference files
// that this package embeds. A topic that no file backs, or a file that no topic
// names, means the split has come apart.
func TestTopicsMatchReferenceFiles(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir("reference")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			want = append(want, strings.TrimSuffix(e.Name(), ".md"))
		}
	}
	slices.Sort(want)
	if got := Topics(); !slices.Equal(got, want) {
		t.Errorf("Topics() = %v, want %v (skill/reference/*.md)", got, want)
	}
}

// TestTopicMatchesFileOnDisk checks that the text of a topic is its file on disk
// with the docs.sh markers stripped, the same as Text is for SKILL.md.
func TestTopicMatchesFileOnDisk(t *testing.T) {
	t.Parallel()
	for _, name := range Topics() {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile("reference/" + name + ".md")
			if err != nil {
				t.Fatal(err)
			}
			got, err := Topic(name)
			if err != nil {
				t.Fatal(err)
			}
			if want := strip(string(raw)); got != want {
				t.Errorf("Topic(%q) does not match reference/%s.md stripped", name, name)
			}
			for i, line := range strings.Split(got, "\n") {
				if isMarker(line) {
					t.Errorf("Topic(%q) line %d is a docs.sh marker: %q", name, i+1, line)
				}
			}
		})
	}
}

// TestTopicUnknownNamesWhatExists checks that an unknown topic is an error that
// names the topics that exist. A caller can then report it, or fall back,
// without guessing at the list itself.
func TestTopicUnknownNamesWhatExists(t *testing.T) {
	t.Parallel()
	_, err := Topic("nope")
	if err == nil {
		t.Fatal(`Topic("nope") = nil error, want one naming the topics that exist`)
	}
	for _, name := range Topics() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("Topic(\"nope\") error %q does not name topic %q", err, name)
		}
	}
}

func TestStrip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "a marker introducing a block keeps the blank line before it",
			in:   "text\n\n<!-- liar:run -->\n```sh\n$ liar -h\n```\n",
			want: "text\n\n```sh\n$ liar -h\n```\n",
		},
		{
			name: "a marker alone between blank lines takes one blank with it",
			in:   "text\n\n<!-- liar:stop -->\n\nmore\n",
			want: "text\n\nmore\n",
		},
		{
			name: "consecutive markers collapse to a single blank line",
			in:   "text\n\n<!-- liar:stop -->\n\n<!-- liar:run -->\n```sh\n$ x\n```\n",
			want: "text\n\n```sh\n$ x\n```\n",
		},
		{
			name: "a marker with an argument is a marker",
			in:   "a\n\n<!-- liar:root /home/you/mock -->\n\nb\n",
			want: "a\n\nb\n",
		},
		{
			name: "an ordinary HTML comment is not a marker",
			in:   "a\n\n<!-- a note -->\n\nb\n",
			want: "a\n\n<!-- a note -->\n\nb\n",
		},
		{
			name: "prose naming a marker inline is untouched",
			in:   "the `<!-- liar:run -->` marker tells it to run\n",
			want: "the `<!-- liar:run -->` marker tells it to run\n",
		},
		{
			name: "a document with no markers is unchanged",
			in:   "# Title\n\nbody\n",
			want: "# Title\n\nbody\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := strip(tt.in); got != tt.want {
				t.Errorf("strip(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}

// wordBudget is how many words SKILL.md may hand an agent. The count is of Text,
// which is what `liar docs` prints and `liar mcp` sends. Every session reads all
// of it before its first useful call. That up-front reading is most of what an
// agent pays to use liar instead of code it already knows. A word that is added
// is paid for by a word that is cut.
const wordBudget = 2394

// TestTextFitsItsWordBudget checks that the skill stays exactly at its budget.
// A later cut then cannot leave slack that a later addition spends unseen.
// Growing the skill means raising wordBudget on purpose.
func TestTextFitsItsWordBudget(t *testing.T) {
	t.Parallel()
	switch got := len(strings.Fields(Text)); {
	case got > wordBudget:
		t.Errorf("SKILL.md is %d words as liar docs prints it, over its budget of %d. Cut %d words, "+
			"or raise wordBudget deliberately: every agent session reads all of it first", got, wordBudget, got-wordBudget)
	case got < wordBudget:
		t.Errorf("SKILL.md is %d words as liar docs prints it, under its budget of %d: lower wordBudget to %d, "+
			"so the words you cut cannot be spent later without anyone deciding to", got, wordBudget, got)
	}
}

// TestFrontmatterFollowsTheAgentSkillsFormat checks the frontmatter against the
// Agent Skills format (agentskills.io/specification). A client reads the
// frontmatter before it loads anything else. An agent that installs this copy
// with liar export skill sees only the frontmatter until it decides that the
// skill applies. The checks are the limits of the format itself.
func TestFrontmatterFollowsTheAgentSkillsFormat(t *testing.T) {
	t.Parallel()
	rest, ok := strings.CutPrefix(raw, "---\n")
	if !ok {
		t.Fatal("SKILL.md does not open with YAML frontmatter")
	}
	front, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatal("SKILL.md's frontmatter is not closed by ---")
	}
	var fields map[string]any
	if err := yaml.Unmarshal([]byte(front), &fields); err != nil {
		t.Fatalf("the frontmatter is not YAML: %v", err)
	}
	known := []string{"name", "description", "license", "compatibility", "metadata", "allowed-tools"}
	for key := range fields {
		if !slices.Contains(known, key) {
			t.Errorf("frontmatter field %q is not one the format defines (%s)", key, strings.Join(known, ", "))
		}
	}
	text := func(key string) string {
		v, _ := fields[key].(string)
		return v
	}
	// liar export skill installs into .agents/skills/liar, and the format
	// wants the name to be the name of the folder.
	name := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	tests := []struct {
		rule string
		ok   bool
	}{
		{"name is liar, the folder liar export skill writes", text("name") == "liar"},
		{"name is 1-64 lowercase letters, digits and single inner hyphens", name.MatchString(text("name")) && len(text("name")) <= 64},
		{"description is 1-1024 characters", text("description") != "" && utf8.RuneCountInString(text("description")) <= 1024},
		{"description says when to use the skill", strings.Contains(text("description"), "Use when")},
		{"compatibility, when set, is 1-500 characters", fields["compatibility"] == nil || text("compatibility") != "" && utf8.RuneCountInString(text("compatibility")) <= 500},
		{"SKILL.md is under 500 lines", strings.Count(front+body, "\n") < 500},
	}
	for _, tt := range tests {
		if !tt.ok {
			t.Errorf("%s: frontmatter is\n%s", tt.rule, front)
		}
	}
}

// TestBuiltinsTopicNamesEveryMember checks the builtins topic. It must name every
// member that each embedded library exports, in the section of that library. It
// must name no member that a library does not have. The members are hidden, so
// std.objectFields cannot list them, and an agent reads them here. A member is
// named in backticks, alone or with its parameters.
func TestBuiltinsTopicNamesEveryMember(t *testing.T) {
	t.Parallel()
	topic, err := Topic("builtins")
	if err != nil {
		t.Fatal(err)
	}
	sections := map[string]string{} // "liar/api.libsonnet" maps to its section of the topic
	for _, part := range strings.Split(topic, "\n## ")[1:] {
		head, body, _ := strings.Cut(part, "\n")
		sections[strings.Trim(head, "`")] = body
	}
	files := eval.BuiltinFiles()
	vm := jsonnet.MakeVM()
	vm.Importer(&jsonnet.MemoryImporter{Data: func() map[string]jsonnet.Contents {
		out := map[string]jsonnet.Contents{}
		for name, b := range files {
			out[name] = jsonnet.MakeContents(string(b))
		}
		return out
	}()})
	named := regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_]*)[(`]")
	for _, lib := range slices.Sorted(maps.Keys(files)) {
		t.Run(lib, func(t *testing.T) {
			out, err := vm.EvaluateAnonymousSnippet("members.jsonnet", "std.objectFieldsAll(import '"+lib+"')")
			if err != nil {
				t.Fatal(err)
			}
			var members []string
			if err := json.Unmarshal([]byte(out), &members); err != nil {
				t.Fatal(err)
			}
			section, ok := sections[lib]
			if !ok {
				t.Fatalf("the builtins topic has no section ## `%s`", lib)
			}
			for _, m := range members {
				if !strings.Contains(section, "`"+m+"`") && !strings.Contains(section, "`"+m+"(") {
					t.Errorf("the builtins topic's %s section does not name %s", lib, m)
				}
			}
			for _, m := range named.FindAllStringSubmatch(section, -1) {
				if strings.Contains(m[0], "(") && !slices.Contains(members, m[1]) {
					t.Errorf("the builtins topic's %s section names %s(…), which %s does not have", lib, m[1], lib)
				}
			}
		})
	}
	if len(sections) != len(files) {
		t.Errorf("the builtins topic has %d library sections, the binary embeds %d", len(sections), len(files))
	}
}
