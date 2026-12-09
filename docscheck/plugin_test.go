package docscheck

import (
	"strings"
	"testing"
)

// TestDocsShowTheTemplates holds each file the docs' page says the container
// skill writes to the template the skill copies, byte for byte. The page marks
// the block with docs.sh's liar:write marker, which also writes it into the
// page's scratch tree.
func TestDocsShowTheTemplates(t *testing.T) {
	t.Parallel()
	const pagePath = "docs/with-the-plugin.md"
	page := read(t, repo(pagePath))
	tests := []struct {
		marker   string
		template string
	}{
		{"<!-- liar:write Dockerfile -->", "plugin/skills/container/templates/Dockerfile"},
		{"<!-- liar:write compose.yaml -->", "plugin/skills/container/templates/compose.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.template, func(t *testing.T) {
			t.Parallel()
			_, after, ok := strings.Cut(page, tt.marker+"\n")
			if !ok {
				t.Fatalf("%s has no %s", pagePath, tt.marker)
			}
			open, body, ok := strings.Cut(after, "\n")
			if !ok || !strings.HasPrefix(open, "```") {
				t.Fatalf("%s is not followed by a fenced block", tt.marker)
			}
			body, _, ok = strings.Cut(body, "```\n")
			if !ok {
				t.Fatalf("the block after %s is not closed", tt.marker)
			}
			if want := read(t, repo(tt.template)); body != want {
				t.Errorf("the block after %s is\n%s\nwant %s:\n%s", tt.marker, body, tt.template, want)
			}
		})
	}
}

// TestInstallNamesTheDocsWays checks that the plugin's install skill installs
// liar only the ways the docs' install section names, so the two cannot drift
// apart.
func TestInstallNamesTheDocsWays(t *testing.T) {
	t.Parallel()
	const skillPath, docsPath = "plugin/skills/install/SKILL.md", "docs/README.md"
	skill := read(t, repo(skillPath))
	docs := read(t, repo(docsPath))
	for _, way := range []string{
		"go install github.com/ph-s/liar/cmd/liar@latest",
		"https://github.com/ph-s/liar/releases",
		"ghcr.io/ph-s/liar",
	} {
		if !strings.Contains(skill, way) {
			t.Errorf("%s does not name %q", skillPath, way)
		}
		if !strings.Contains(docs, way) {
			t.Errorf("%s does not name %q, which the install skill does", docsPath, way)
		}
	}
}
