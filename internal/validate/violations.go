package validate

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// maxDepth stops the walk when a schema refers to itself through $defs and the
// instance does not get smaller. The instance is finite, so ordinary recursion
// ends on its own. This limit only guards against a $ref cycle.
const maxDepth = 64

// Violations returns every failure it can attribute to a place in the instance.
// Each failure has the form "<path>: <the library's own message>", for example
// `$.lines[0].qty: type: two has type "string", want "integer"`. An empty slice
// means the instance is valid.
//
// The library stops at its first failure and gives no instance location
// (doc.go). So Violations walks the schema and the instance together and asks
// the library again for each part. A property is validated against its own
// subschema. A node's own keywords (required, type, additionalProperties,
// minItems) are validated against the same schema with its children replaced by
// schemas that accept anything. Every answer is still the library's. Nothing
// here decides validity.
//
// There are two deliberate limits. First, a node reports one own-level failure
// plus one failure for each missing required property. Probing every keyword
// separately would be a second validator.
//
// Second, the walk does not descend into a node whose schema has a $ref to
// anything but a root $defs entry, or has a $dynamicRef, not, if,
// dependentSchemas, patternProperties, prefixItems, an items array,
// unevaluatedItems or unevaluatedProperties (see descendable). Which part is to
// blame is that keyword's question, so the walk reports the library's message
// at that node's path. If several properties fail below such
// a node, that message can still name a different one on each run.
//
// The walk takes apart allOf, anyOf and oneOf (see combined). The library's own
// message for them names the first failing property of a Go map, and that
// property changes from run to run.
//
// Violations also holds a string to its schema's `format` where formats names
// it, which the library does not do (see formatViolations). Those violations
// follow the structural ones.
func (s *Schema) Violations(instance any) []string {
	root := s.resolved.Schema()
	w := &walker{defs: root.Defs, ids: s.ids, cache: map[*jsonschema.Schema]*jsonschema.Resolved{root: s.resolved}}
	var out []string
	if s.resolved.Validate(instance) != nil {
		out = w.walk(root, instance, "$", 0)
	}
	return append(out, w.formatViolations(root, instance, "$", 0)...)
}

// Accepts reports whether instance holds to the schema's structure, as JSON
// Schema validates it. It treats `format` as an annotation and does not assert
// it, and it builds no message. Violations also holds a string to its format by
// walking every alternative a value could be. On a spec with many anyOf schemas
// that costs minutes, where Accepts costs seconds. Defining Accepts as
// "Violations returns nothing" was rejected for that cost.
func (s *Schema) Accepts(instance any) bool {
	return s.resolved.Validate(instance) == nil
}

type walker struct {
	// defs is the root's $defs. The walk re-attaches it to every subschema it
	// resolves, so an internal "#/$defs/x" reference still resolves when a
	// subschema is the root of its own resolution. A reference into the root
	// $defs is the only $ref shape the walk descends into.
	defs map[string]*jsonschema.Schema
	// ids holds the root $defs entries that have an $id, keyed by that $id.
	// A bundle of schema files has each file under $defs with its file name as
	// its $id. One file refers to another as "Category.json". The walk follows
	// that reference like "#/$defs/x".
	ids   map[string]*jsonschema.Schema
	cache map[*jsonschema.Schema]*jsonschema.Resolved
}

func (w *walker) walk(sch *jsonschema.Schema, instance any, path string, depth int) []string {
	res, err := w.resolve(sch)
	if err != nil {
		return []string{path + ": " + err.Error()}
	}
	if depth >= maxDepth {
		return []string{fmt.Sprintf("%s: the schema nests more than %d levels deep here (does a $ref lead back to itself?), so what is below was not checked", path, maxDepth)}
	}
	failure := res.Validate(instance)
	if failure == nil {
		return nil
	}

	// A bare "$ref" to a root $defs entry is transparent. The walk follows it
	// at the same path, because the instance did not move.
	if target := w.deref(sch); target != nil {
		return w.walk(target, instance, path, depth+1)
	}
	if !descendable(sch) {
		return []string{message(path, failure)}
	}

	out := w.ownLevel(sch, instance, path)
	switch v := instance.(type) {
	case map[string]any:
		// Go map order is not stable, and the report must be.
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if child, ok := sch.Properties[k]; ok {
				out = append(out, w.walk(child, v[k], path+"."+k, depth+1)...)
			}
		}
	case []any:
		if sch.Items != nil {
			for i, elem := range v {
				out = append(out, w.walk(sch.Items, elem, fmt.Sprintf("%s[%d]", path, i), depth+1)...)
			}
		}
	}

	out = append(out, w.combined(sch, instance, path, depth)...)

	if len(out) == 0 {
		// The walk could not attribute the failure, so a keyword it does not
		// take apart failed. Report the library's message so the failure is
		// not lost.
		out = append(out, message(path, failure))
	}
	return distinct(out)
}

// distinct returns out without repeated violations, keeping the first of each.
// The walk visits a node and each part of its allOf at the same path. Without
// this, a property that several of them declare would be reported once for
// each. An OpenAPI model that extends another through allOf often declares a
// property again.
func distinct(out []string) []string {
	seen := make(map[string]bool, len(out))
	kept := out[:0]
	for _, v := range out {
		if !seen[v] {
			seen[v] = true
			kept = append(kept, v)
		}
	}
	return kept
}

// combined returns the violations of the node's allOf, anyOf and oneOf.
//
// Every part of an allOf must hold. So combined reports each part's violations
// unchanged, at the node's own path.
//
// The parts of an anyOf or a oneOf are alternatives, so which one is to blame
// is not the walk's question. Instead combined reports one violation at the
// node. It names the alternatives and what each one refuses. It is built from
// the walk of each alternative, in order. The library's message for the
// combinator instead joins whatever the library hit first in each alternative.
//
// What an alternative refuses is given at a path from the node, written with @
// as in JSONPath. A caller puts its own place in front of a violation by
// replacing the leading $ (the data check writes data/Pet.json[0]). A $ left
// inside the message would then name a different place than the one in front.
func (w *walker) combined(sch *jsonschema.Schema, instance any, path string, depth int) []string {
	var out []string
	for _, part := range sch.AllOf {
		out = append(out, w.walk(part, instance, path, depth+1)...)
	}
	for _, c := range []struct {
		keyword string
		alts    []*jsonschema.Schema
		atMost  int // the alternatives that may accept the instance
	}{{"anyOf", sch.AnyOf, -1}, {"oneOf", sch.OneOf, 1}} {
		if v := w.alternatives(c.keyword, c.alts, c.atMost, instance, path, depth); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// alternatives returns the violation of an anyOf (atMost -1) or a oneOf
// (atMost 1) at path. It returns "" if the alternatives hold, which means some
// alternative accepts the instance and, for a oneOf, no more than one does.
func (w *walker) alternatives(keyword string, alts []*jsonschema.Schema, atMost int, instance any, path string, depth int) string {
	if len(alts) == 0 {
		return ""
	}
	var accepted []string
	var refused []string
	for i, alt := range alts {
		res, err := w.resolve(alt)
		if err == nil && res.Validate(instance) == nil {
			accepted = append(accepted, strconv.Itoa(i))
			continue
		}
		refused = append(refused, fmt.Sprintf("alternative %d (%s)", i, strings.Join(w.walk(alt, instance, "@", depth+1), "; ")))
	}
	switch {
	case len(accepted) == 0:
		return fmt.Sprintf("%s: %s: none of its %d alternatives accepts it: %s", path, keyword, len(alts), strings.Join(refused, ", "))
	case atMost >= 0 && len(accepted) > atMost:
		return fmt.Sprintf("%s: %s: alternatives %s each accept it, and exactly one may", path, keyword, strings.Join(accepted, ", "))
	}
	return ""
}

// ownLevel validates the node against itself with its children neutralised.
// Every subschema under properties and items is replaced by one that accepts
// anything, so only this node's own keywords can fail. ownLevel probes each
// missing required property on its own. A reader most wants that failure named
// individually, and it is the cheapest to isolate honestly, in a schema that
// holds nothing but `required: [one field]`.
func (w *walker) ownLevel(sch *jsonschema.Schema, instance any, path string) []string {
	var out []string
	rest := neutralise(sch)

	if len(sch.Required) > 0 {
		for _, name := range sch.Required {
			probe := &jsonschema.Schema{Required: []string{name}}
			res, err := w.resolve(probe)
			if err != nil {
				continue
			}
			if failure := res.Validate(instance); failure != nil {
				out = append(out, message(path, failure))
			}
		}
		rest.Required = nil // reported above, so do not report it twice
	}

	res, err := w.resolve(rest)
	if err != nil {
		return out
	}
	if failure := res.Validate(instance); failure != nil {
		out = append(out, message(path, failure))
	}
	return out
}

// neutralise returns a copy of sch with every child subschema replaced by one
// that accepts any value. It keeps `additionalProperties: false` and the
// property names that it is defined against. "Unexpected field" is an own-level
// failure, and it cannot be checked without them.
func neutralise(sch *jsonschema.Schema) *jsonschema.Schema {
	out := *sch
	// combined reports these. If they stayed, the library would fail this node
	// for them too.
	out.AllOf, out.AnyOf, out.OneOf = nil, nil, nil
	if len(sch.Properties) > 0 {
		out.Properties = make(map[string]*jsonschema.Schema, len(sch.Properties))
		for name := range sch.Properties {
			out.Properties[name] = &jsonschema.Schema{}
		}
	}
	if sch.Items != nil {
		out.Items = &jsonschema.Schema{}
	}
	if sch.AdditionalProperties != nil && !isFalseSchema(sch.AdditionalProperties) {
		out.AdditionalProperties = &jsonschema.Schema{}
	}
	return &out
}

// deref returns the root $defs entry that a reference names, either as
// "#/$defs/name" or by the entry's own $id. It returns nil for anything else.
// That includes a pointer to somewhere other than $defs, a pointer into the
// middle of an entry, and a reference to a schema the root was not given.
func (w *walker) deref(sch *jsonschema.Schema) *jsonschema.Schema {
	if def, ok := w.ids[sch.Ref]; ok {
		return def
	}
	const prefix = "#/$defs/"
	if !strings.HasPrefix(sch.Ref, prefix) {
		return nil
	}
	name := strings.TrimPrefix(sch.Ref, prefix)
	if strings.Contains(name, "/") {
		return nil
	}
	return w.defs[name]
}

// descendable reports whether a node's failure can be attributed to its parts.
// Some keywords decide what a failing subschema means. For example, `not` wants
// a subschema to fail. The walk stops where one of these keywords appears.
// The walk does not stop for allOf, anyOf or oneOf, because combined reports them.
func descendable(sch *jsonschema.Schema) bool {
	return sch.Ref == "" && sch.DynamicRef == "" &&
		sch.Not == nil && sch.If == nil && len(sch.DependentSchemas) == 0 &&
		len(sch.PatternProperties) == 0 && len(sch.PrefixItems) == 0 &&
		len(sch.ItemsArray) == 0 && sch.UnevaluatedItems == nil &&
		sch.UnevaluatedProperties == nil
}

// resolve compiles one subschema so the library can validate against it
// directly. The root's $defs travel with it, so an internal $ref still
// resolves. No Loader is registered here either, so a reference that the schema
// cannot satisfy locally is an error and not a fetch.
//
// resolve works on a copy. The library requires a schema to be a tree. A
// subschema and the root's $defs are two nodes of the same tree. A subschema
// that is itself a def would appear twice and the library would reject it
// before validating anything. A JSON round trip makes an independent copy, and
// it uses the library's own vocabulary.
func (w *walker) resolve(sch *jsonschema.Schema) (*jsonschema.Resolved, error) {
	if res, ok := w.cache[sch]; ok {
		return res, nil
	}
	copied, err := cloneWithDefs(sch, w.defs)
	if err != nil {
		return nil, err
	}
	res, err := copied.Resolve(&jsonschema.ResolveOptions{BaseURI: nativeBaseURI})
	if err != nil {
		return nil, err
	}
	w.cache[sch] = res
	return res, nil
}

func cloneWithDefs(sch *jsonschema.Schema, defs map[string]*jsonschema.Schema) (*jsonschema.Schema, error) {
	var out jsonschema.Schema
	if err := roundTrip(sch, &out); err != nil {
		return nil, err
	}
	if out.Defs == nil && len(defs) > 0 {
		var copied map[string]*jsonschema.Schema
		if err := roundTrip(defs, &copied); err != nil {
			return nil, err
		}
		out.Defs = copied
	}
	return &out, nil
}

func roundTrip(from, to any) error {
	data, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, to)
}

// isFalseSchema reports whether sch is the JSON Schema `false`. The library
// models `false` as a schema with an empty `not`, and marshals it back to the
// bare literal.
func isFalseSchema(sch *jsonschema.Schema) bool {
	if sch == nil {
		return false
	}
	data, err := json.Marshal(sch)
	return err == nil && string(data) == "false"
}

// message returns one violation in the form "<path>: <message>". It removes the
// library's "validating root: " prefix, because path already says where in the
// instance the failure is, and the prefix says where in the schema.
func message(path string, err error) string {
	return path + ": " + strings.TrimPrefix(err.Error(), "validating root: ")
}
