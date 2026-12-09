package openapi

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/ph-s/liar/internal/jsonpointer"
	"go.yaml.in/yaml/v3"
)

// Warning describes a part of the spec that the mock leaves out, and says why.
type Warning struct {
	// Pointer is the place in the spec, as a JSON pointer after '#': #/paths/~1pets/get.
	Pointer string
	// Line is the line of the spec that Pointer names. It is 0 if the spec cannot be read for one.
	Line int
	// Op is the part of the spec that the warning is about, as a reader names it. It is an
	// operation (GET /pets) or a whole path (path /pets).
	Op string
	// Msg says what the mock left out of Op, or why it left out all of Op.
	Msg string
	// Skipped is true if the mock left out all of Op.
	Skipped bool
}

func (w Warning) String() string {
	if w.Skipped {
		return "skipped " + w.Op + ": " + w.Msg
	}
	return w.Op + ": " + w.Msg
}

func warningSuffix(ws []Warning) string {
	if len(ws) == 0 {
		return ""
	}
	lines := make([]string, len(ws))
	for i, w := range ws {
		lines[i] = w.String()
	}
	return ":\n  " + strings.Join(lines, "\n  ")
}

// pointer returns the JSON pointer to a place in the spec, written after '#'. The errors that
// Parse returns name a place in the same way.
func pointer(keys ...string) string {
	var b strings.Builder
	b.WriteString("#")
	for _, k := range keys {
		b.WriteString("/" + jsonpointer.Escape(k))
	}
	return b.String()
}

// line returns the line of the spec at ptr, a pointer as pointer writes one. That is the line
// that the key is on. It returns 0 if it cannot find the line. The first time a warning asks,
// line reads the spec again as YAML, which JSON also is. A spec with nothing to warn about is
// therefore read only once.
func (a *analyzer) line(ptr string) int {
	if !a.nodesRead {
		a.nodesRead = true
		var doc yaml.Node
		if err := yaml.NewDecoder(bytes.NewReader(a.spec.src)).Decode(&doc); err == nil && len(doc.Content) > 0 {
			a.nodes = doc.Content[0]
		}
	}
	n, line := a.nodes, 0
	for tok := range strings.SplitSeq(strings.TrimPrefix(ptr, "#/"), "/") {
		if n == nil {
			return 0
		}
		tok = jsonpointer.Unescape(tok)
		n, line = child(n, tok)
	}
	return line
}

// merged returns the node that tok names in a merge key (<<: *create) of a mapping, and its
// line. The line is where the merged mapping writes the node. YAML 1.2 has no merge key, but
// the decoder reads one, so the spec that liar reads has the key.
func merged(n *yaml.Node, tok string) (*yaml.Node, int) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "<<" {
			continue
		}
		from := []*yaml.Node{n.Content[i+1]}
		if v := n.Content[i+1]; v.Kind == yaml.SequenceNode {
			from = v.Content
		}
		for _, m := range from {
			if c, line := child(m, tok); c != nil {
				return c, line
			}
		}
	}
	return nil, 0
}

// child returns the node under n that tok names, and the line that it starts on. For a
// mapping, that is the line of the key itself, so a warning points to where the entry is
// written.
func child(n *yaml.Node, tok string) (*yaml.Node, int) {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == tok {
				return n.Content[i+1], n.Content[i].Line
			}
		}
		return merged(n, tok)
	case yaml.SequenceNode:
		if i, err := strconv.Atoi(tok); err == nil && i >= 0 && i < len(n.Content) {
			return n.Content[i], n.Content[i].Line
		}
	}
	return nil, 0
}
