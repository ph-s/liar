package openapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// decodeYAML reads one YAML document into the tree that encoding/json would give for the
// same document written as JSON. The tree is made of map[string]any, []any, string, float64,
// bool and nil.
//
// decodeYAML walks the node tree of yaml.v3 and resolves each plain scalar itself, by the
// YAML 1.2 core schema that an OpenAPI document is written in. It does not decode into a map.
// yaml.v3 follows YAML 1.1 where it can. Its decoder reads `yes` and `on` as booleans for a
// typed target. Decoding into a map rejects a repeated key in its own words, where this
// package wants to name both lines. It has no way to ask where the number in a scalar came
// from. A walk over the nodes makes each of these a decision in this
// package. The YAML reader of go-jsonnet is also YAML 1.1, and it returns JSON once the
// information is lost. An OpenAPI library would validate and normalise the spec. A generator
// that must not guess needs exactly what the spec says.
func decodeYAML(data []byte) (any, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var first yaml.Node
	if err := dec.Decode(&first); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file is empty")
		}
		return nil, fmt.Errorf("reading YAML: %v", err)
	}
	var next yaml.Node
	if err := dec.Decode(&next); !errors.Is(err, io.EOF) {
		return nil, errors.New("the file holds more than one YAML document; an OpenAPI spec is one")
	}
	c := &yamlConverter{budget: maxYAMLNodes, text: maxYAMLText}
	return c.convert(&first, nil)
}

// maxYAMLNodes is the most values that aliases may expand a document to. Each alias is one
// node in the file but a whole subtree in the tree. Without a limit, a few kilobytes of
// nested anchors would expand to gigabytes.
const maxYAMLNodes = 5_000_000

// maxYAMLText is the most bytes of scalar text, keys included, that aliases may expand a
// document to. The count of values does not bound it: a 100 KB string is one value, and the
// tree shares it among its aliases until the import writes each copy out, so a 1 MB spec can
// expand to gigabytes. A fetched spec is at most 16 MiB, so one without aliases is far below it.
const maxYAMLText = 64 << 20

type yamlConverter struct {
	budget int // values left
	text   int // bytes of scalar text left
}

// spend takes the text of one scalar from what is left, and fails once the document has
// expanded past maxYAMLText.
func (c *yamlConverter) spend(s string) error {
	if c.text -= len(s); c.text < 0 {
		return fmt.Errorf("reading YAML: the document expands to more than %d MiB of text through aliases", maxYAMLText>>20)
	}
	return nil
}

// convert turns n into a JSON-shaped value. path is the list of keys that lead to n. It tells
// convert that a scalar is `openapi` or `info.version`. For those two, the source text is what
// counts. So `openapi: 3.1` is the string "3.1", not the number 3.1, and `version: 1.0` keeps
// its trailing zero.
func (c *yamlConverter) convert(n *yaml.Node, path []string) (any, error) {
	if c.budget--; c.budget < 0 {
		return nil, errors.New("reading YAML: the document expands to more than 5 million values through aliases")
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, errors.New("the file is empty")
		}
		return c.convert(n.Content[0], path)
	case yaml.AliasNode:
		return c.convert(n.Alias, path)
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for i, e := range n.Content {
			v, err := c.convert(e, append(path, strconv.Itoa(i)))
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.MappingNode:
		return c.mapping(n, path)
	case yaml.ScalarNode:
		if err := c.spend(n.Value); err != nil {
			return nil, err
		}
		return scalar(n, isVersionPath(path)), nil
	}
	return nil, fmt.Errorf("reading YAML: line %d: unexpected node", n.Line)
}

func isVersionPath(path []string) bool {
	return len(path) == 1 && path[0] == "openapi" ||
		len(path) == 2 && path[0] == "info" && path[1] == "version"
}

func (c *yamlConverter) mapping(n *yaml.Node, path []string) (any, error) {
	out := make(map[string]any, len(n.Content)/2)
	firstAt := make(map[string]int, len(n.Content)/2)
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.AliasNode {
			k = k.Alias
		}
		if k.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("reading YAML: line %d: a mapping key must be a scalar", k.Line)
		}
		if k.Tag == "!!merge" && k.Style&yaml.TaggedStyle == 0 && k.Value == "<<" {
			merges = append(merges, v)
			continue
		}
		key := k.Value
		if err := c.spend(key); err != nil {
			return nil, err
		}
		if line, dup := firstAt[key]; dup {
			return nil, fmt.Errorf("reading YAML: line %d: key %q is repeated (first at line %d)", k.Line, key, line)
		}
		firstAt[key] = k.Line
		val, err := c.convert(v, append(path, key))
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	// A merge key supplies only what the mapping does not already say. That is the rule of
	// YAML itself. So the merges are applied last and never replace a key.
	for _, m := range merges {
		if err := c.merge(out, m, path); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// merge adds to out each key of the merge key's value m that out does not already hold. If m
// lists several mappings, merge does this for each mapping in turn.
func (c *yamlConverter) merge(out map[string]any, m *yaml.Node, path []string) error {
	sources := []*yaml.Node{m}
	if m.Kind == yaml.SequenceNode {
		sources = m.Content
	}
	for _, src := range sources {
		if src.Kind == yaml.AliasNode {
			src = src.Alias
		}
		if src.Kind != yaml.MappingNode {
			return fmt.Errorf("reading YAML: line %d: a merge key (<<) must be a mapping or a list of them", src.Line)
		}
		v, err := c.mapping(src, path)
		if err != nil {
			return err
		}
		merged, _ := v.(map[string]any) // mapping always returns one
		for k, val := range merged {
			if _, ok := out[k]; !ok {
				out[k] = val
			}
		}
	}
	return nil
}

var (
	yamlIntRE   = regexp.MustCompile(`^[-+]?[0-9]+$`)
	yamlOctalRE = regexp.MustCompile(`^0o[0-7]+$`)
	yamlHexRE   = regexp.MustCompile(`^0x[0-9a-fA-F]+$`)
	yamlFloatRE = regexp.MustCompile(`^[-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?$`)
)

// scalar resolves one scalar by the YAML 1.2 core schema. A quoted or block scalar is a
// string. A plain scalar is null, a boolean or a number only if its text says so. `yes`,
// `no`, `on`, `off` and `y` are strings. If asText is true, scalar keeps a number as the
// text that was written.
func scalar(n *yaml.Node, asText bool) any {
	tag := n.Tag
	if n.Style&yaml.TaggedStyle == 0 {
		if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			return n.Value
		}
		tag = resolvePlain(n.Value)
	}
	switch tag {
	case "!!null":
		return nil
	case "!!bool":
		return strings.EqualFold(n.Value, "true")
	case "!!int", "!!float":
		if asText {
			return n.Value
		}
		if f, ok := parseNumber(n.Value); ok {
			return f
		}
	}
	return n.Value
}

func resolvePlain(s string) string {
	switch s {
	case "", "~", "null", "Null", "NULL":
		return "!!null"
	case "true", "True", "TRUE", "false", "False", "FALSE":
		return "!!bool"
	case ".inf", ".Inf", ".INF", "+.inf", "+.Inf", "+.INF", "-.inf", "-.Inf", "-.INF", ".nan", ".NaN", ".NAN":
		return "!!float"
	}
	switch {
	case yamlIntRE.MatchString(s), yamlOctalRE.MatchString(s), yamlHexRE.MatchString(s):
		return "!!int"
	case yamlFloatRE.MatchString(s):
		return "!!float"
	}
	return "!!str"
}

func parseNumber(s string) (float64, bool) {
	switch strings.ToLower(strings.TrimPrefix(s, "+")) {
	case ".inf":
		return math.Inf(1), true
	case "-.inf":
		return math.Inf(-1), true
	case ".nan":
		return math.NaN(), true
	}
	base, digits := 10, s
	switch {
	case strings.HasPrefix(s, "0x"):
		base, digits = 16, s[2:]
	case strings.HasPrefix(s, "0o"):
		base, digits = 8, s[2:]
	}
	if base != 10 {
		i, err := strconv.ParseUint(digits, base, 64)
		return float64(i), err == nil
	}
	f, err := strconv.ParseFloat(s, 64)
	// An int too large for a float64 is still a number to JSON. ParseFloat reports ErrRange
	// only for a value beyond the range of a float64.
	return f, err == nil
}
