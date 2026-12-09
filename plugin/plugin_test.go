package plugin

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/ph-s/liar/internal/testutil"
)

// read returns a file of the repository as text, failing the test if it
// cannot.
func read(tb testing.TB, rel string) string {
	tb.Helper()
	b, err := os.ReadFile(testutil.Root(tb, rel))
	if err != nil {
		tb.Fatal(err)
	}
	return string(b)
}

// TestMarketplaceListsThisPlugin checks the two manifests Claude Code reads:
// `/plugin marketplace add ph-s/liar` reads the marketplace at the repository
// root, and `/plugin install liar@liar` follows its source to plugin/.
func TestMarketplaceListsThisPlugin(t *testing.T) {
	t.Parallel()
	var market struct {
		Name    string
		Plugins []struct{ Name, Source string }
	}
	if err := json.Unmarshal([]byte(read(t, ".claude-plugin/marketplace.json")), &market); err != nil {
		t.Fatalf("marketplace.json: %v", err)
	}
	var manifest struct{ Name, Description, License, Icon string }
	if err := json.Unmarshal([]byte(read(t, "plugin/.claude-plugin/plugin.json")), &manifest); err != nil {
		t.Fatalf("plugin.json: %v", err)
	}
	tests := []struct {
		rule string
		ok   bool
	}{
		{"the marketplace is named liar, as liar@liar says", market.Name == "liar"},
		{"the marketplace lists one plugin", len(market.Plugins) == 1},
		{"its source is ./plugin", len(market.Plugins) == 1 && market.Plugins[0].Source == "./plugin"},
		{"its name is the manifest's", len(market.Plugins) == 1 && market.Plugins[0].Name == manifest.Name},
		{"the plugin is named liar, as liar@liar says", manifest.Name == "liar"},
		{"the plugin has a description", manifest.Description != ""},
		{"the plugin carries the repository's licence", manifest.License == "Apache-2.0"},
	}
	for _, tt := range tests {
		if !tt.ok {
			t.Errorf("%s: marketplace %+v, plugin %+v", tt.rule, market, manifest)
		}
	}
	checkLogo(t, "icon", manifest.Icon)
}

// TestCodexMarketplaceListsThisPlugin checks the two manifests Codex reads:
// `codex plugin marketplace add ph-s/liar` reads the marketplace in
// .agents/plugins/, and `codex plugin add liar@liar` follows its source to
// plugin/, where Codex reads .codex-plugin/plugin.json. Both agents install
// the one plugin, so its name, description, licence and page are the ones
// Claude Code's manifest gives.
func TestCodexMarketplaceListsThisPlugin(t *testing.T) {
	t.Parallel()
	type source struct{ Source, Path string }
	var market struct {
		Name    string
		Plugins []struct {
			Name     string
			Source   source
			Category string
			Policy   struct{ Installation, Authentication string }
		}
	}
	if err := json.Unmarshal([]byte(read(t, ".agents/plugins/marketplace.json")), &market); err != nil {
		t.Fatalf("marketplace.json: %v", err)
	}
	var codex struct {
		Name, Version, Description, License, Homepage, Skills string
		Author                                                struct{ Name string }
		Interface                                             struct {
			DisplayName, ShortDescription, LongDescription, DeveloperName, Category string
			Capabilities                                                            []string
			DefaultPrompt                                                           []string
			BrandColor                                                              string
			ComposerIcon, ComposerIconDark, Logo, LogoDark                          string
		}
	}
	if err := json.Unmarshal([]byte(read(t, "plugin/.codex-plugin/plugin.json")), &codex); err != nil {
		t.Fatalf(".codex-plugin/plugin.json: %v", err)
	}
	var claude struct{ Name, Description, License, Homepage string }
	if err := json.Unmarshal([]byte(read(t, "plugin/.claude-plugin/plugin.json")), &claude); err != nil {
		t.Fatalf(".claude-plugin/plugin.json: %v", err)
	}
	in := codex.Interface
	prompts := len(in.DefaultPrompt) <= 3
	for _, p := range in.DefaultPrompt {
		prompts = prompts && p != "" && utf8.RuneCountInString(p) <= 128
	}
	tests := []struct {
		rule string
		ok   bool
	}{
		{"the marketplace is named liar, as liar@liar says", market.Name == "liar"},
		{"the marketplace lists one plugin", len(market.Plugins) == 1},
		{"its source is the local folder ./plugin", len(market.Plugins) == 1 && market.Plugins[0].Source == source{"local", "./plugin"}},
		{"its name is the manifest's", len(market.Plugins) == 1 && market.Plugins[0].Name == codex.Name},
		{"its category is the manifest's", len(market.Plugins) == 1 && market.Plugins[0].Category == in.Category},
		{"it can be installed, and asks for nothing at install", len(market.Plugins) == 1 && market.Plugins[0].Policy.Installation == "AVAILABLE" && market.Plugins[0].Policy.Authentication == "ON_INSTALL"},
		{"the plugin's name is the one Claude Code's manifest gives", codex.Name == claude.Name},
		{"its description, licence and page are Claude Code's", codex.Description == claude.Description && codex.License == claude.License && codex.Homepage == claude.Homepage},
		{"it has a version", regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(codex.Version)},
		{"it has an author", codex.Author.Name != ""},
		{"its skills are the folder Claude Code reads", codex.Skills == "./skills/"},
		{"the name shown is 1-30 characters", in.DisplayName != "" && utf8.RuneCountInString(in.DisplayName) <= 30},
		{"the short description is 1-30 characters", in.ShortDescription != "" && utf8.RuneCountInString(in.ShortDescription) <= 30},
		{"it has a long description, a developer and a category", in.LongDescription != "" && in.DeveloperName != "" && in.Category != ""},
		{"it names its capabilities, if only as []", in.Capabilities != nil},
		{"it suggests at most 3 prompts of 1-128 characters", prompts},
		{"the brand colour is #RRGGBB", regexp.MustCompile(`^#[0-9a-fA-F]{6}$`).MatchString(in.BrandColor)},
	}
	for _, tt := range tests {
		if !tt.ok {
			t.Errorf("%s: marketplace %+v, plugin %+v", tt.rule, market, codex)
		}
	}
	for field, path := range map[string]string{
		"composerIcon": in.ComposerIcon, "composerIconDark": in.ComposerIconDark,
		"logo": in.Logo, "logoDark": in.LogoDark,
	} {
		checkLogo(t, field, path)
	}
}

// checkLogo holds an image a manifest names to what both agents' plugin
// directories take: a path in the plugin that starts with ./, to a square PNG
// of at least 48 px. A PNG and not liar's SVG, because the directories refuse
// an SVG with a <style> block, which is where liar's artwork keeps its colours.
func checkLogo(t *testing.T, field, path string) {
	t.Helper()
	rel, ok := strings.CutPrefix(path, "./")
	if !ok || strings.Contains(rel, "..") {
		t.Errorf("%s: %q is not a path in the plugin that starts with ./", field, path)
		return
	}
	f, err := os.Open(testutil.Root(t, "plugin/"+rel))
	if err != nil {
		t.Errorf("%s: %v", field, err)
		return
	}
	defer f.Close()
	img, err := png.DecodeConfig(f)
	if err != nil {
		t.Errorf("%s: %s is not a PNG: %v", field, path, err)
		return
	}
	if img.Width != img.Height || img.Width < 48 {
		t.Errorf("%s: %s is %dx%d, want a square of at least 48 px", field, path, img.Width, img.Height)
	}
}

// TestSkillsFollowTheAgentSkillsFormat holds each skill to the rules
// skill/skill_test.go holds liar's own skill to, with the name of the skill's
// folder in place of liar: Claude Code calls a plugin's skill by its folder,
// as /liar:<folder>, and Codex reads the same frontmatter.
func TestSkillsFollowTheAgentSkillsFormat(t *testing.T) {
	t.Parallel()
	dirs, err := os.ReadDir(testutil.Root(t, "plugin/skills"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatal("plugin/skills holds no skill")
	}
	known := []string{"name", "description", "license", "compatibility", "metadata", "allowed-tools"}
	name := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	for _, dir := range dirs {
		t.Run(dir.Name(), func(t *testing.T) {
			t.Parallel()
			raw := read(t, filepath.ToSlash(filepath.Join("plugin/skills", dir.Name(), "SKILL.md")))
			rest, ok := strings.CutPrefix(raw, "---\n")
			if !ok {
				t.Fatal("SKILL.md does not open with YAML frontmatter")
			}
			front, _, ok := strings.Cut(rest, "\n---\n")
			if !ok {
				t.Fatal("SKILL.md's frontmatter is not closed by ---")
			}
			var fields map[string]any
			if err := yaml.Unmarshal([]byte(front), &fields); err != nil {
				t.Fatalf("the frontmatter is not YAML: %v", err)
			}
			for key := range fields {
				if !slices.Contains(known, key) {
					t.Errorf("frontmatter field %q is not one the format defines (%s)", key, strings.Join(known, ", "))
				}
			}
			text := func(key string) string {
				v, _ := fields[key].(string)
				return v
			}
			tests := []struct {
				rule string
				ok   bool
			}{
				{"name is the folder's", text("name") == dir.Name()},
				{"name is 1-64 lowercase letters, digits and single inner hyphens", name.MatchString(text("name")) && len(text("name")) <= 64},
				{"description is 1-1024 characters", text("description") != "" && utf8.RuneCountInString(text("description")) <= 1024},
				{"description says when to use the skill", strings.Contains(text("description"), "Use when")},
				{"SKILL.md is under 500 lines", strings.Count(raw, "\n") < 500},
			}
			for _, tt := range tests {
				if !tt.ok {
					t.Errorf("%s: frontmatter is\n%s", tt.rule, front)
				}
			}
		})
	}
}
