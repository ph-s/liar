package docscheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const featuresPage = "docs/reference/features.md"

// cliJSON is what liar's TestCLIJSON writes to cmd/liar/testdata/cli.json: every command with
// its flags, the MCP tools and the built-in libraries.
type cliJSON struct {
	Commands []struct {
		Name   string `json:"name"`
		Hidden bool   `json:"hidden"`
		Flags  []struct {
			Name string `json:"name"`
		} `json:"flags"`
	} `json:"commands"`
	Tools     []string `json:"tools"`
	Libraries []string `json:"libraries"`
}

// These are the sections of the features page where a tool and a library must be listed. The
// name of a tool is also a word elsewhere on the page, as store and test are, so the section
// matters.
const (
	featureToolSection    = "The MCP tools"
	featureLibrarySection = "The built-in libraries"
)

var featureLevels = []string{"Experimental", "Beta", "Stable"}

var codeSpan = regexp.MustCompile("`([^`]+)`")

// featureSurface is what the features page must list.
type featureSurface struct {
	commands, flags, tools, libraries []string
}

// binarySurface returns the surface of the binary that cli.json describes. It leaves out the
// root command and help, because neither is a feature, and --help is on every command. It also
// leaves out the flags under completion. Cobra generates them, and systest/commands-exist.sh
// could not check a mention of them on a page against the binary.
func binarySurface(cli cliJSON) featureSurface {
	var s featureSurface
	for _, c := range cli.Commands {
		if c.Hidden {
			continue
		}
		if c.Name != "liar" && c.Name != "liar help" {
			s.commands = append(s.commands, c.Name)
		}
		if strings.HasPrefix(c.Name, "liar completion") {
			continue
		}
		for _, f := range c.Flags {
			if f.Name != "help" && !slices.Contains(s.flags, f.Name) {
				s.flags = append(s.flags, f.Name)
			}
		}
	}
	s.tools = cli.Tools
	s.libraries = cli.Libraries
	return s
}

// featureProblems returns what the list of features in page lacks. The rows of the list are
// the tables under "## Features". A row names what is in the code spans of its first cell.
func featureProblems(page string, want featureSurface) []string {
	var problems []string
	spans := map[string][]string{} // section to the spans of its rows
	var all []string
	section, inList := "", false
	for line := range strings.Lines(page) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "## "):
			inList = line == "## Features"
			continue
		case strings.HasPrefix(line, "### "):
			section = strings.TrimPrefix(line, "### ")
			continue
		case !inList || !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "|---") || strings.HasPrefix(line, "| feature |"):
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 3 {
			problems = append(problems, fmt.Sprintf("row %q does not have 3 cells", line))
			continue
		}
		if level := strings.TrimSpace(cells[2]); !slices.Contains(featureLevels, level) {
			problems = append(problems, fmt.Sprintf("row %q has the unknown level %q", strings.TrimSpace(cells[0]), level))
		}
		for _, m := range codeSpan.FindAllStringSubmatch(cells[0], -1) {
			spans[section] = append(spans[section], m[1])
			all = append(all, m[1])
		}
	}
	if len(all) == 0 {
		return append(problems, "no feature is listed under ## Features")
	}
	for _, c := range want.commands {
		if !slices.ContainsFunc(all, func(s string) bool { return s == c || strings.HasPrefix(s, c+" ") }) {
			problems = append(problems, "command "+c+" is not listed")
		}
	}
	for _, f := range want.flags {
		if !slices.ContainsFunc(all, func(s string) bool { return slices.Contains(strings.Fields(s), "--"+f) }) {
			problems = append(problems, "flag --"+f+" is not listed")
		}
	}
	for _, tool := range want.tools {
		if !slices.Contains(spans[featureToolSection], tool) {
			problems = append(problems, "tool "+tool+" is not listed under "+featureToolSection)
		}
	}
	for _, lib := range want.libraries {
		if !slices.Contains(spans[featureLibrarySection], lib) {
			problems = append(problems, "library "+lib+" is not listed under "+featureLibrarySection)
		}
	}
	return problems
}

// TestFeaturesPageListsTheBinary checks the feature list of the docs against what the binary
// has. A new command, flag, tool or library then cannot ship without a row and a level.
func TestFeaturesPageListsTheBinary(t *testing.T) {
	t.Parallel()
	var cli cliJSON
	if err := json.Unmarshal([]byte(read(t, repo("cmd/liar/testdata/cli.json"))), &cli); err != nil {
		t.Fatalf("cli.json: %v", err)
	}
	if len(cli.Commands) == 0 || len(cli.Tools) == 0 || len(cli.Libraries) == 0 {
		t.Fatal("cli.json lists no commands, tools or libraries; run go test ./cmd/liar -update in liar")
	}
	for _, p := range featureProblems(read(t, repo(featuresPage)), binarySurface(cli)) {
		t.Errorf("%s: %s", featuresPage, p)
	}
}

func TestFeatureProblems(t *testing.T) {
	t.Parallel()
	want := featureSurface{
		commands:  []string{"liar serve"},
		flags:     []string{"port"},
		tools:     []string{"routes"},
		libraries: []string{"liar/api.libsonnet"},
	}
	for _, tt := range []struct{ file, problem string }{
		{"complete.md", ""},
		{"missing-command.md", "command liar serve is not listed"},
		{"missing-flag.md", "flag --port is not listed"},
		{"missing-tool.md", "tool routes is not listed"},
		{"tool-in-wrong-section.md", "tool routes is not listed"},
		{"missing-library.md", "library liar/api.libsonnet is not listed"},
		{"unknown-level.md", `unknown level "Alpha"`},
		{"no-list.md", "no feature is listed"},
	} {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(filepath.Join("testdata", "features", tt.file))
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(featureProblems(string(b), want), "\n")
			if tt.problem == "" && got != "" {
				t.Errorf("got problems:\n%s", got)
			}
			if !strings.Contains(got, tt.problem) {
				t.Errorf("got %q, want it to name %q", got, tt.problem)
			}
		})
	}
}
