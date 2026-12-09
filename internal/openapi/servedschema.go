package openapi

import (
	"slices"
	"strings"
)

// servedSchema returns schema, a spec schema, as one JSON Schema document that a served
// body is checked against. The schema is converted. Every schema/ file that it reaches is
// under $defs. No writeOnly field is required at any depth, because the mock never shows
// one.
//
// A schema that is only a $ref is built once. The responses of a large spec refer to the
// same few hundred components, and each component bundles every schema that it reaches.
func (a *analyzer) servedSchema(schema any) (map[string]any, error) {
	ref, onlyRef := "", false
	if m := obj(schema); len(m) == 1 {
		ref, onlyRef = str(m["$ref"]), m["$ref"] != nil
	}
	if onlyRef {
		if doc, ok := a.served[ref]; ok {
			return doc, nil
		}
	}
	doc, err := a.buildServedSchema(schema)
	if err == nil && onlyRef {
		if a.served == nil {
			a.served = map[string]map[string]any{}
		}
		a.served[ref] = doc
	}
	return doc, err
}

func (a *analyzer) buildServedSchema(schema any) (map[string]any, error) {
	converted, err := a.toJSONSchema(schema, 0)
	if err != nil {
		return nil, err
	}
	defs := map[string]any{"_root.json": schemaFile("_root", converted)}
	queue := []any{converted}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ref := range refsIn(cur) {
			stem := strings.TrimSuffix(strings.SplitN(ref, "#", 2)[0], ".json")
			if _, have := defs[stem+".json"]; have || a.schemas[stem] == nil {
				continue
			}
			defs[stem+".json"] = a.schemas[stem]
			queue = append(queue, a.schemas[stem])
		}
	}
	for k, d := range defs {
		defs[k] = excuseWriteOnly(d, defs)
	}
	return map[string]any{"$ref": "#/$defs/_root.json", "$defs": defs}, nil
}

// excuseWriteOnly returns v with no writeOnly field required, at any depth. This is what
// "ignoring" in lib/schemas.libsonnet does for a record as it is served.
func excuseWriteOnly(v any, defs map[string]any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, c := range v {
			out[k] = excuseWriteOnly(c, defs)
		}
		if req, ok := v["required"].([]any); ok && obj(v["properties"]) != nil {
			kept := slices.DeleteFunc(slices.Clone(req), func(r any) bool { return writeOnlyField(obj(v["properties"])[str(r)], defs) })
			out["required"] = kept
			if len(kept) == 0 {
				delete(out, "required")
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, c := range v {
			out[i] = excuseWriteOnly(c, defs)
		}
		return out
	}
	return v
}

// writeOnlyField reports whether the schema of a property is writeOnly, or the schema
// file that it refers to is writeOnly.
func writeOnlyField(prop any, defs map[string]any) bool {
	p := obj(prop)
	ref := obj(defs[strings.SplitN(str(p["$ref"]), "#", 2)[0]])
	return p["writeOnly"] == true || ref["writeOnly"] == true
}
