package docscheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

const routerPage = "docs/reference/router.md"

// schemaNode is the part of a JSON Schema that a field table shows.
type schemaNode struct {
	Ref         string                `json:"$ref"`
	Type        string                `json:"type"`
	Description string                `json:"description"`
	Enum        []json.RawMessage     `json:"enum"`
	Minimum     *int64                `json:"minimum"`
	Maximum     *int64                `json:"maximum"`
	Items       *schemaNode           `json:"items"`
	Examples    []json.RawMessage     `json:"examples"`
	Properties  schemaFields          `json:"properties"`
	Defs        map[string]schemaNode `json:"$defs"`
}

type schemaField struct {
	name string
	node schemaNode
}

// schemaFields holds the properties of a schema in the order in which the file
// gives them. A map would lose the order, which the table keeps.
type schemaFields []schemaField

func (f *schemaFields) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if _, err := dec.Token(); err != nil { // the opening brace
		return err
	}
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return err
		}
		var node schemaNode
		if err := dec.Decode(&node); err != nil {
			return err
		}
		*f = append(*f, schemaField{fmt.Sprint(name), node})
	}
	return nil
}

// resolve returns the schema that n refers to, or n if it refers to none.
func (n schemaNode) resolve(root schemaNode) (schemaNode, error) {
	if n.Ref == "" {
		return n, nil
	}
	def, ok := root.Defs[strings.TrimPrefix(n.Ref, "#/$defs/")]
	if !ok {
		return schemaNode{}, fmt.Errorf("no schema at %q", n.Ref)
	}
	return def, nil
}

// typeText says in words which values n allows.
func (n schemaNode) typeText(root schemaNode) (string, error) {
	n, err := n.resolve(root)
	if err != nil {
		return "", err
	}
	switch {
	case len(n.Enum) > 0:
		values := make([]string, len(n.Enum))
		for i, v := range n.Enum {
			values[i] = "`" + strings.Trim(string(v), `"`) + "`"
		}
		return strings.Join(values, ", "), nil
	case n.Items != nil:
		item, err := n.Items.typeText(root)
		return "array of " + item + "s", err
	case n.Type == "":
		return "any JSON value", nil
	case n.Minimum != nil && n.Maximum != nil:
		return fmt.Sprintf("%s, %d to %d", n.Type, *n.Minimum, *n.Maximum), nil
	case n.Minimum != nil:
		return fmt.Sprintf("%s, %d or more", n.Type, *n.Minimum), nil
	}
	return n.Type, nil
}

// fieldTable returns the fields of the schema at pointer as a Markdown table.
// The pointer is "#" or "#/$defs/<name>". The prefix goes before each name.
func fieldTable(root schemaNode, pointer, prefix string) (string, error) {
	node := root
	if pointer != "#" {
		var err error
		if node, err = (schemaNode{Ref: pointer}).resolve(root); err != nil {
			return "", err
		}
	}
	if len(node.Properties) == 0 {
		return "", fmt.Errorf("the schema at %q has no properties", pointer)
	}
	var b strings.Builder
	b.WriteString("| field | type | meaning | example |\n|---|---|---|---|\n")
	for _, f := range node.Properties {
		typ, err := f.node.typeText(root)
		if err != nil {
			return "", err
		}
		if f.node.Description == "" || len(f.node.Examples) == 0 {
			return "", fmt.Errorf("%s in %q needs a description and an example", f.name, pointer)
		}
		fmt.Fprintf(&b, "| `%s%s` | %s | %s | `%s` |\n", prefix, f.name, typ, f.node.Description, f.node.Examples[0])
	}
	return b.String(), nil
}

// fillSchemaTables replaces the text between each
// <!-- schema-fields <file><pointer> [prefix] --> marker and the next
// <!-- /schema-fields --> marker with a field table. It returns the new page
// and the number of tables that it filled.
func fillSchemaTables(page string, load func(file string) (schemaNode, error)) (string, int, error) {
	const open, end = "<!-- schema-fields ", "<!-- /schema-fields -->"
	var out strings.Builder
	for n := 0; ; n++ {
		before, rest, found := strings.Cut(page, open)
		out.WriteString(before)
		if !found {
			return out.String(), n, nil
		}
		args, rest, ok := strings.Cut(rest, " -->")
		if !ok {
			return "", n, fmt.Errorf("a %q marker does not end", open)
		}
		_, after, ok := strings.Cut(rest, end)
		if !ok {
			return "", n, fmt.Errorf("%s%s has no %q after it", open, args, end)
		}
		target, prefix, _ := strings.Cut(args, " ")
		file, pointer, _ := strings.Cut(target, "#")
		root, err := load(file)
		if err != nil {
			return "", n, err
		}
		table, err := fieldTable(root, "#"+pointer, prefix)
		if err != nil {
			return "", n, fmt.Errorf("%s: %w", file, err)
		}
		out.WriteString(open + args + " -->\n" + table + end)
		page = after
	}
}

// TestSchemaTables holds each field table in the router reference to liar's
// JSON Schemas, in schema/. The prose around the tables is written by hand, and
// -update rewrites only the tables. liar's own tests hold the schemas to what
// liar decodes.
func TestSchemaTables(t *testing.T) {
	path := repo(routerPage)
	was := read(t, path)
	got, n, err := fillSchemaTables(was, func(file string) (schemaNode, error) {
		var root schemaNode
		raw, err := os.ReadFile(repo("schema/" + file))
		if err != nil {
			return root, err
		}
		return root, json.Unmarshal(raw, &root)
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatalf("%s has no <!-- schema-fields --> tables", routerPage)
	}
	holdPage(t, path, was, got)
}
