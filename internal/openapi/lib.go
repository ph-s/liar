package openapi

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"text/template"
)

// The libraries that a mock is written with are text/template files. Their delimiters are
// Jsonnet comments, /*{{ and }}*/, so each file is valid Jsonnet as it stands. The jsonnetfmt
// tool and an editor can read it, and a test can evaluate it. An action writes what the
// generator decides. After an action comes a stand-in, between {{if false}} and {{end}}. Jsonnet
// reads the stand-in in the file itself, and the template never writes it.
const (
	libLeft  = "/*{{"
	libRight = "}}*/"
)

// checkSource is lib/check.libsonnet, the library that the records in data/ are checked
// against. The generator writes the tables of what each data/ file holds. The rest is the
// same for every spec.
//
//go:embed check.libsonnet
var checkSource string

var checkTemplate = template.Must(template.New("check.libsonnet").Delims(libLeft, libRight).Parse(checkSource))

// checkTableLocals are the tables that the generator writes into lib/check.libsonnet, in the
// place where a model's identifier is used.
var checkTableLocals = []string{"models", "data", "schemaFiles"}

func emitCheck(p *Plan) (string, error) {
	var b strings.Builder
	// The template already ends the line that the tables end on.
	tables := strings.TrimSuffix(checkTables(p), "\n")
	err := checkTemplate.Execute(&b, struct{ Tables string }{tables})
	return b.String(), err
}

// checkTables returns the Jsonnet text of the tables for lib/check.libsonnet. It lists the
// models that the records of each data/ file can hold, and what each file holds and is
// checked against.
func checkTables(p *Plan) string {
	var b strings.Builder
	ms := make([]*model, len(p.data))
	for i, d := range p.data {
		ms[i] = d.model
	}
	sortModelsByStem(ms)
	if slices.ContainsFunc(p.data, func(d *recordSet) bool { return len(d.schema.deps) > 0 || d.schema.ignoring != "" }) {
		b.WriteString("local schemaFiles = import 'schemas.libsonnet';\n")
	}
	for _, m := range ms {
		fmt.Fprintf(&b, "local %s = import %s;\n", m.ident, literal("../model/"+m.stem+".libsonnet"))
	}

	b.WriteString("\n// Each model a record can hold: the fields it declares, or null where its schema allows\n")
	b.WriteString("// fields it does not name or rejects them itself, and its fields that hold another model's\n")
	b.WriteString("// record or a list of them, or an inline object, described the same way.\nlocal models = {\n")
	for _, cm := range p.check {
		fields := "null"
		if cm.fields != nil {
			fields = literalLine(stringsAny(cm.fields))
		}
		fmt.Fprintf(&b, "%s: { fields: %s, nested: %s },\n", literal(cm.name), fields, literalLine(cm.nested))
	}
	b.WriteString("};\n")

	b.WriteString("\n// Each data/ file: its records, how a route serves one, its schema, the fields a lookup\n")
	b.WriteString("// finds a record by, and the fields that name a record, or a list of them.\nlocal data = {\n")
	for _, d := range p.data {
		m := d.model
		refs := map[string]any{}
		for field, ref := range d.refs {
			r := map[string]any{"model": ref.model, "field": ref.field}
			if ref.list {
				r["list"] = true
			}
			refs[field] = r
		}
		fmt.Fprintf(&b, "%s: {\n", literal(m.name))
		fmt.Fprintf(&b, "file: %s,\n", literal("data/"+m.stem+".json"))
		fmt.Fprintf(&b, "records: import %s,\n", literal("../data/"+m.stem+".json"))
		fmt.Fprintf(&b, "new: %s.new,\n", m.ident)
		fmt.Fprintf(&b, "schema: %s,\n", emitBundle(d.schema))
		fmt.Fprintf(&b, "keys: %s,\n", literalLine(stringsAny(d.keys)))
		fmt.Fprintf(&b, "refs: %s,\n", literalLine(refs))
		b.WriteString("},\n")
	}
	b.WriteString("};\n")
	return b.String()
}
