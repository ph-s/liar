// Package skill embeds the agent skill in the binary. So `liar docs` prints,
// and `liar mcp` sends at initialize, the text that this binary was built with.
// It is never a copy installed separately, which can predate or postdate the
// binary. The package also embeds skill/reference/*.md. These are the topics
// that `liar docs <topic>` and the MCP docs tool fetch on request, instead of
// carrying them on every turn.
//
// The package lives here, beside the files it embeds, because go:embed cannot
// reach a parent directory. So cmd/liar cannot embed ../../skill/SKILL.md
// itself.
package skill

import (
	"embed"
	"fmt"
	"sort"
	"strings"
)

// raw is SKILL.md as systest/docs.sh reads it, with the markers. Only Text
// should use it.
//
//go:embed SKILL.md
var raw string

// Text is the skill as the binary ships it. It is raw without the marker
// comments.
var Text = strip(raw)

//go:embed reference
var referenceDir embed.FS

// topics holds the content of each skill/reference/*.md file. The key is the
// base name without the extension, such as "router" for reference/router.md.
// The markers are stripped the same way as for Text.
var topics = loadTopics()

// loadTopics reads referenceDir once at startup. It panics on an error. embed.FS
// cannot actually produce one, because the files it lists were compiled into
// this binary. A failure here would mean that the build itself is broken.
func loadTopics() map[string]string {
	entries, err := referenceDir.ReadDir("reference")
	if err != nil {
		panic(err)
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := referenceDir.ReadFile("reference/" + e.Name())
		if err != nil {
			panic(err)
		}
		out[strings.TrimSuffix(e.Name(), ".md")] = strip(string(b))
	}
	return out
}

// Topics returns the names that Topic accepts, sorted.
func Topics() []string {
	names := make([]string, 0, len(topics))
	for name := range topics {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Topic returns the text of one reference topic, with the markers stripped, the
// same as Text. If the name is unknown, the error names the topics that exist.
func Topic(name string) (string, error) {
	if t, ok := topics[name]; ok {
		return t, nil
	}
	return "", fmt.Errorf("unknown topic %q, want one of: %s", name, strings.Join(Topics(), ", "))
}

// strip removes the `<!-- liar:... -->` lines and the blank line that each one
// leaves behind. The markers tell systest/docs.sh which blocks to execute. That
// runner belongs to this repository and is no part of the product. If it were
// swapped tomorrow, what an agent is told would not change. The markers would
// also read as instructions from the binary, not as scaffolding. For example,
// `liar:root` names a directory that does not exist. An agent cannot tell that
// from a fact that liar asserts.
func strip(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "<!-- liar:") && strings.HasSuffix(t, "-->") {
			// A marker sits on its own line between blank ones. Dropping the
			// blank line that follows keeps the paragraph spacing of the file.
			// It is dropped only if a blank line already precedes the marker.
			// A marker that introduces a fenced block then keeps its one blank
			// line.
			if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" &&
				i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "" {
				i++
			}
			continue
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n")
}
