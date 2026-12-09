package openapi

import (
	"maps"
	"slices"

	"github.com/ph-s/liar/internal/jsonpointer"
)

// branch is one alternative of a oneOf or anyOf, with the values of its discriminator's
// property that choose it.
type branch struct {
	schema any
	model  *model // the component it refers to, or nil for an inline schema
	values []string
}

// discrimination is what a discriminator says about a oneOf or anyOf. prop is the property
// whose value chooses an alternative. keyword is the keyword that the alternatives are listed
// under. branches holds the alternatives that some value chooses. fallback is the alternative
// that OpenAPI 3.2's defaultMapping chooses when the property is absent or holds a value that
// nothing maps. It is a reference to the component, or nil if there is none.
type discrimination struct {
	prop     string
	keyword  string
	branches []branch
	fallback any
}

// discriminated reads a oneOf or anyOf whose discriminator names a property. For each value of
// that property, it finds the alternative that the value chooses. It uses the discriminator's
// mapping first. If the mapping does not name the value, it uses the name of the component
// that an alternative refers to, as OpenAPI says. It also finds the alternative that
// defaultMapping chooses for any other value. It keeps only the alternatives that some value
// chooses, in the order the schema lists them. ok is false for a schema with no discriminator,
// or one that chooses no alternative. Such a schema keeps its first alternative.
//
// A discriminator is read only beside the oneOf or anyOf it chooses between. A discriminator
// on a parent that its children reach through allOf, with no oneOf, describes nothing that a
// value is drawn from or checked against. It is left as it is.
func (a *analyzer) discriminated(sm map[string]any) (out discrimination, ok bool) {
	d := obj(sm["discriminator"])
	out.prop = str(d["propertyName"])
	if out.prop == "" {
		return discrimination{}, false
	}
	var alts []any
	for _, k := range []string{"oneOf", "anyOf"} {
		if l := asList(sm[k]); len(l) > 0 {
			out.keyword, alts = k, l
			break
		}
	}
	if alts == nil {
		return discrimination{}, false
	}
	// Leave out a defaultMapping that names no component, as for a mapping value that names
	// none. What it would choose is not a schema that the mock has a model and a file for.
	if m := a.mappedModel(str(d["defaultMapping"])); m != nil {
		out.fallback = map[string]any{"$ref": fragment("/components/schemas/" + jsonpointer.Escape(m.name))}
	}
	mapping := obj(d["mapping"])
	explicit := map[*model][]string{}
	for _, v := range slices.Sorted(maps.Keys(mapping)) {
		if m := a.mappedModel(str(mapping[v])); m != nil {
			explicit[m] = append(explicit[m], v)
		}
	}
	for _, alt := range alts {
		m := a.modelOf(alt)
		b := branch{schema: alt, model: m}
		switch {
		case m == nil:
		case len(explicit[m]) > 0:
			b.values = explicit[m]
		default:
			b.values = []string{m.name}
		}
		if len(b.values) > 0 {
			out.branches = append(out.branches, b)
		}
	}
	return out, len(out.branches) > 0 || out.fallback != nil
}

// mappedModel returns the model that a discriminator mapping's value names. The value is a
// reference to a component, or a component's bare name.
func (a *analyzer) mappedModel(v string) *model {
	if name, rest, ok := componentOf(v); ok {
		if rest == "" {
			return a.models[name]
		}
		return nil
	}
	return a.models[v]
}

// alternative returns the alternative of a oneOf or anyOf that a value is drawn from. It also
// returns the discriminator property and value that choose it, if any. It picks the
// alternative that defaultMapping chooses, drawn as it is, because a value drawn for the
// property is one that nothing else maps. Otherwise it picks the first alternative that a
// discriminator value chooses. Otherwise it picks the first alternative listed.
func (a *analyzer) alternative(sm map[string]any) (alt any, prop, value string, ok bool) {
	if d, ok := a.discriminated(sm); ok {
		if d.fallback != nil {
			return d.fallback, "", "", true
		}
		return d.branches[0].schema, d.prop, d.branches[0].values[0], true
	}
	for _, k := range []string{"oneOf", "anyOf"} {
		if alts := asList(sm[k]); len(alts) > 0 {
			return alts[0], "", "", true
		}
	}
	return nil, "", "", false
}

// discriminatorSchema rewrites a discriminated oneOf or anyOf, already converted, as an
// equivalent JSON Schema. The property is required and is one of the values. Each value holds
// the rest of the object to its alternative's schema alone. A validator then reports a body's
// mistakes against the alternative that the body's own property names, not against every
// alternative. If defaultMapping names an alternative (fallback, converted), the property may
// be left out or hold any value. An object whose property holds none of the values is held to
// that alternative instead.
func discriminatorSchema(s map[string]any, d discrimination, converted []any, fallback any) map[string]any {
	prop, branches := d.prop, d.branches
	delete(s, d.keyword)
	var values []any
	all := asList(s["allOf"])
	for i, b := range branches {
		for _, v := range b.values {
			values = append(values, v)
			all = append(all, map[string]any{
				"if": map[string]any{
					"properties": map[string]any{prop: map[string]any{"const": v}},
					"required":   []any{prop},
				},
				"then": converted[i],
			})
		}
	}
	if fallback != nil && len(values) == 0 {
		s["allOf"] = append(all, fallback)
		return s
	}
	if fallback != nil {
		s["allOf"] = append(all, map[string]any{
			"if":   map[string]any{"properties": map[string]any{prop: map[string]any{"enum": values}}, "required": []any{prop}},
			"else": fallback,
		})
		return s
	}
	s["allOf"] = all
	props := copyMap(obj(s["properties"]))
	if have, ok := props[prop]; ok {
		props[prop] = map[string]any{"allOf": []any{have, map[string]any{"enum": values}}}
	} else {
		props[prop] = map[string]any{"enum": values}
	}
	s["properties"] = props
	if req := asList(s["required"]); !containsValue(req, prop) {
		s["required"] = append(slices.Clip(req), prop)
	}
	return s
}
