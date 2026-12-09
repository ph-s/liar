package openapi

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ph-s/liar/internal/jsonpointer"
)

const dialect = "https://json-schema.org/draft/2020-12/schema"

// These are the keywords whose values are schemas, grouped by shape. Everything else in a
// schema (enum, const, default, examples, required and so on) is data, and the code copies it
// as it is. So a property that happens to be called `nullable` or `example` is never mistaken
// for the keyword.
var (
	schemaValued = []string{"items", "additionalProperties", "not", "contains", "propertyNames",
		"if", "then", "else", "unevaluatedItems", "unevaluatedProperties", "additionalItems", "contentSchema"}
	schemaMapped = []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"}
	schemaListed = []string{"allOf", "anyOf", "oneOf", "prefixItems"}
)

// openapiOnly holds the 3.0 schema keywords that are not JSON Schema. A 3.1 schema keeps
// whatever it has, because it is JSON Schema already and a validator ignores what it does not
// know.
var openapiOnly = map[string]bool{"discriminator": true, "xml": true, "externalDocs": true}

// componentOf returns the name of the component schema that a `$ref` points at, and the
// pointer within it, if the reference points into components/schemas at all. It reads the
// reference as lookup does, so #/components/schemas/a%2Fb is a pointer to b inside the
// schema a.
func componentOf(ref string) (name, rest string, ok bool) {
	if !strings.HasPrefix(ref, "#") {
		return "", "", false
	}
	tokens, err := refTokens(ref)
	if err != nil || len(tokens) < 3 || tokens[0] != "components" || tokens[1] != "schemas" {
		return "", "", false
	}
	for _, tok := range tokens[3:] {
		rest += "/" + jsonpointer.Escape(tok)
	}
	return tokens[2], rest, true
}

// toJSONSchema converts one spec schema to JSON Schema 2020-12. A reference to a component
// becomes a reference to the component's file, which a route bundles beside the schema that it
// validates against. Any other local reference is inlined.
func (a *analyzer) toJSONSchema(v any, depth int) (any, error) {
	if depth > 64 {
		return nil, fmt.Errorf("schema nests more than 64 levels deep through references that are not components")
	}
	s, ok := v.(map[string]any)
	if !ok {
		return v, nil // true, false, or a malformed schema that is left for the validator to report
	}
	ref, ok := s["$ref"].(string)
	if !ok {
		return a.convertKeywords(copyMap(s), depth)
	}
	if name, rest, ok := componentOf(ref); ok {
		m := a.models[name]
		if m == nil {
			return nil, fmt.Errorf("$ref %q: there is no components/schemas/%s", ref, name)
		}
		out := copyMap(s)
		out["$ref"] = m.stem + ".json"
		if rest != "" {
			out["$ref"] = m.stem + ".json" + fragment(rest)
		}
		return a.convertKeywords(out, depth)
	}
	target, err := a.spec.lookup(ref)
	if err != nil {
		return nil, err
	}
	return a.toJSONSchema(target, depth+1)
}

func (a *analyzer) convertKeywords(s map[string]any, depth int) (map[string]any, error) {
	// Read the discriminator before convert30, which drops it because 2020-12 has no such
	// keyword.
	d, discriminated := a.discriminated(s)
	if a.spec.v30 {
		convert30(s)
	}
	if err := a.convertSubschemas(s, depth); err != nil {
		return nil, err
	}
	if discriminated {
		converted := make([]any, len(d.branches))
		for i, b := range d.branches {
			c, err := a.toJSONSchema(b.schema, depth+1)
			if err != nil {
				return nil, err
			}
			converted[i] = c
		}
		var fallback any
		if d.fallback != nil {
			c, err := a.toJSONSchema(d.fallback, depth+1)
			if err != nil {
				return nil, err
			}
			fallback = c
		}
		s = discriminatorSchema(s, d, converted, fallback)
	}
	return s, nil
}

// convertSubschemas converts, in place, each keyword of s whose value is a schema, a map of
// schemas or a list of schemas.
func (a *analyzer) convertSubschemas(s map[string]any, depth int) error {
	for _, k := range schemaValued {
		if sub, ok := s[k]; ok {
			c, err := a.toJSONSchema(sub, depth+1)
			if err != nil {
				return err
			}
			s[k] = c
		}
	}
	for _, k := range schemaMapped {
		if subs, ok := s[k].(map[string]any); ok {
			out, err := a.convertMapped(subs, depth)
			if err != nil {
				return err
			}
			s[k] = out
		}
	}
	for _, k := range schemaListed {
		if subs, ok := s[k].([]any); ok {
			out, err := a.convertListed(subs, depth)
			if err != nil {
				return err
			}
			s[k] = out
		}
	}
	return nil
}

// convertMapped returns subs, a map of schemas, with each schema converted.
func (a *analyzer) convertMapped(subs map[string]any, depth int) (map[string]any, error) {
	out := make(map[string]any, len(subs))
	for name, sub := range subs {
		c, err := a.toJSONSchema(sub, depth+1)
		if err != nil {
			return nil, err
		}
		out[name] = c
	}
	return out, nil
}

// convertListed returns subs, a list of schemas, with each schema converted.
func (a *analyzer) convertListed(subs []any, depth int) ([]any, error) {
	out := make([]any, len(subs))
	for i, sub := range subs {
		c, err := a.toJSONSchema(sub, depth+1)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// convert30 rewrites, in place, the 3.0 dialect's own keywords as 2020-12 writes them.
func convert30(s map[string]any) {
	for k := range s {
		if openapiOnly[k] || strings.HasPrefix(k, "x-") {
			delete(s, k)
		}
	}
	if nullable, _ := s["nullable"].(bool); nullable {
		allowNull(s)
	}
	delete(s, "nullable")
	if ex, ok := s["example"]; ok {
		if _, has := s["examples"]; !has {
			s["examples"] = []any{ex}
		}
		delete(s, "example")
	}
	for _, pair := range [][2]string{{"exclusiveMinimum", "minimum"}, {"exclusiveMaximum", "maximum"}} {
		excl, bound := pair[0], pair[1]
		if b, ok := s[excl].(bool); ok {
			delete(s, excl)
			if limit, has := s[bound]; b && has {
				s[excl] = limit
				delete(s, bound)
			}
		}
	}
}

// allowNull widens the type of s to accept null. It also widens the enum of s, if s has one.
// This is what 3.0's nullable: true means.
func allowNull(s map[string]any) {
	switch t := s["type"].(type) {
	case string:
		s["type"] = []any{t, "null"}
	case []any:
		if !containsValue(t, "null") {
			s["type"] = append(t, "null")
		}
	}
	if enum, ok := s["enum"].([]any); ok && !containsValue(enum, nil) {
		s["enum"] = append(enum, nil)
	}
}

// schemaFile returns the JSON that a schema/ file holds: the converted schema, its dialect, and
// an $id that is the file's own name. The $id lets a route bundle the schema under another
// schema's $defs and still have `"$ref": "Pet.json"` find it with no loader.
func schemaFile(stem string, converted any) map[string]any {
	out := map[string]any{}
	if m, ok := converted.(map[string]any); ok {
		out = copyMap(m)
	} else if b, ok := converted.(bool); ok && !b {
		out["not"] = map[string]any{}
	}
	out["$schema"] = dialect
	out["$id"] = stem + ".json"
	return out
}

// closure returns every schema file that the one at root reaches through `$ref`, sorted, and
// without root. A route bundles them all, because the validator resolves nothing that it is
// not handed.
func (a *analyzer) closure(root string) []string {
	seen := map[string]bool{root: true}
	queue := []string{root}
	var out []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		refs, ok := a.refsOf[cur]
		if !ok {
			refs = refsIn(a.schemas[cur])
			a.refsOf[cur] = refs
		}
		for _, ref := range refs {
			stem := strings.TrimSuffix(strings.SplitN(ref, "#", 2)[0], ".json")
			if _, ok := a.schemas[stem]; ok && !seen[stem] {
				seen[stem] = true
				out = append(out, stem)
				queue = append(queue, stem)
			}
		}
	}
	slices.Sort(out)
	return out
}

// refsIn returns every reference in a generated schema, without data (see walkRefs).
func refsIn(v any) []string {
	var out []string
	_ = walkRefs(v, "", false, func(ref, _ string, _ map[string]any) error {
		out = append(out, ref)
		return nil
	})
	return out
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	maps.Copy(out, m)
	return out
}

func containsValue(list []any, v any) bool {
	return slices.Contains(list, v)
}
