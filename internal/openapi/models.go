package openapi

import (
	"fmt"
	"maps"
	"slices"
)

type model struct {
	name   string // as components/schemas names it
	stem   string // schema/<stem>.json and model/<stem>.libsonnet
	ident  string // the local a file binds it to
	schema any    // as the spec has it

	// These fields are read from schema once, because every part of the mock that names the
	// model asks for them.
	objectish bool           // its values are objects, so new(fields) merges fields with +
	mapOnly   bool           // it declares no fields, only additionalProperties, so its keys are data
	props     map[string]any // its top-level fields, with allOf's branches merged in
	readOnly  []string       // its fields marked readOnly: they belong to the server, and a request may leave them out
	writeOnly []string       // its fields marked writeOnly: they belong to a client, and no response shows them
	component int            // its strongly connected component among the models' references

	// What the model's new() is. If the model is nothing but a reference to another model,
	// new() is that model's. Otherwise it is value, merged with or replaced by fields. uses
	// holds the models and natives that value uses.
	alias *model
	value value
	uses  uses

	// These fields are set where a discriminator chooses between the model's alternatives.
	// choose is the property. choices holds the value that each of the property's values
	// starts from, in the order the alternatives are listed. new() picks by the property that
	// the fields hold. If the fields hold none, it picks fallback, which is the value of the
	// alternative that defaultMapping names, if there is one. Otherwise it picks the first
	// choice. value is then the one that new() picks for no fields.
	choose   string
	choices  []choice
	fallback value
}

// choice is one value of a discriminator's property, with the value that a record holding it
// is drawn from.
type choice struct {
	is string
	v  value
}

// addModels names a model for each component schema, reads the model's facts, and converts its
// schema to the schema/ file that a request body is checked against.
func (a *analyzer) addModels() error {
	components := obj(obj(a.spec.root["components"])["schemas"])
	idents := newNamer(false)
	for _, name := range slices.Sorted(maps.Keys(components)) {
		a.models[name] = &model{
			name:   name,
			stem:   a.stems.unique(fileStem(name)),
			ident:  idents.unique(identifier(name)),
			schema: components[name],
		}
	}
	for _, name := range slices.Sorted(maps.Keys(a.models)) {
		m := a.models[name]
		m.objectish = a.objectish(m.schema, 0)
		m.props = a.properties(m.schema)
		sm := obj(a.resolved(m.schema))
		m.mapOnly = len(m.props) == 0 && sm["allOf"] == nil && obj(sm["additionalProperties"]) != nil
		m.readOnly, m.writeOnly = a.markedFields(m.props, "readOnly"), a.markedFields(m.props, "writeOnly")
		converted, err := a.toJSONSchema(m.schema, 0)
		if err != nil {
			return fmt.Errorf("components/schemas/%s: %w", name, err)
		}
		a.schemas[m.stem] = schemaFile(m.stem, converted)
	}
	a.findCycles()
	return nil
}

// planModels decides what each model's new() is. It runs once every model's facts are known,
// because a model's value calls the models that it refers to.
func (a *analyzer) planModels() {
	for _, name := range slices.Sorted(maps.Keys(a.models)) {
		m := a.models[name]
		m.uses = newUses()
		if alias := a.modelOf(m.schema); alias != nil {
			m.alias = alias
			if alias != m {
				m.uses.models[alias.name] = alias
			}
			continue
		}
		d := drawer{a: a, self: m}
		if dm, ok := a.discriminated(obj(m.schema)); ok {
			m.chooses(d, dm)
		}
		v, ok := d.value(m.schema, modelSeed, m.name, 0)
		switch {
		case ok:
			m.value = v
		case m.objectish:
			m.value = emptyValue
		default:
			m.value = nullValue
		}
		m.uses.add(m.value)
	}
}

// chooses sets the choices that m's new() picks between by the property of dm. It draws their
// values with d.
func (m *model) chooses(d drawer, dm discrimination) {
	m.choose = dm.prop
	m.choices = d.choices(dm.branches, dm.prop, m.name)
	for _, c := range m.choices {
		m.uses.add(c.v)
	}
	if dm.fallback != nil {
		m.fallback = emptyValue
		if v, ok := d.value(dm.fallback, modelSeed, m.name, 1); ok {
			m.fallback = v
		}
		m.uses.add(m.fallback)
	}
}

// choices returns a choice for each value of prop that chooses a branch. Each choice holds
// what the values of the model name that hold it start from. That is the empty value if the
// branch gives none.
func (d drawer) choices(branches []branch, prop, name string) []choice {
	var out []choice
	for _, b := range branches {
		for _, is := range b.values {
			v, ok := d.chosen(b.schema, prop, is, modelSeed, name, 0)
			if !ok {
				v = emptyValue
			}
			out = append(out, choice{is, v})
		}
	}
	return out
}

// findCycles groups the models into strongly connected components (Tarjan), so that a model
// can tell a reference that leads back to itself from one that ends.
func (a *analyzer) findCycles() {
	t := tarjan{
		models:  a.models,
		edges:   a.modelEdges(),
		index:   map[string]int{},
		low:     map[string]int{},
		onStack: map[string]bool{},
	}
	for _, name := range slices.Sorted(maps.Keys(a.models)) {
		if _, seen := t.index[name]; !seen {
			t.visit(name)
		}
	}
}

// modelEdges returns, for each model, the models that its schema refers to.
func (a *analyzer) modelEdges() map[string][]string {
	edges := map[string][]string{}
	for name, m := range a.models {
		for _, ref := range refsIn(m.schema) {
			if to, _, ok := componentOf(ref); ok && a.models[to] != nil {
				edges[name] = append(edges[name], to)
			}
		}
	}
	return edges
}

// tarjan is the walk of findCycles over the models' references. It holds each model's index in
// the order that the walk reached it, the lowest index that the model reaches back to, and the
// stack of the models that are not yet in a component.
type tarjan struct {
	models     map[string]*model
	edges      map[string][]string
	index, low map[string]int
	onStack    map[string]bool
	stack      []string
	next       int
	comp       int
}

// visit walks the models that v refers to. If v is the first model of its component that the
// walk reached, visit numbers every model of that component.
func (t *tarjan) visit(v string) {
	t.index[v], t.low[v] = t.next, t.next
	t.next++
	t.stack = append(t.stack, v)
	t.onStack[v] = true
	for _, w := range t.edges[v] {
		if _, seen := t.index[w]; !seen {
			t.visit(w)
			t.low[v] = min(t.low[v], t.low[w])
		} else if t.onStack[w] {
			t.low[v] = min(t.low[v], t.index[w])
		}
	}
	if t.low[v] != t.index[v] {
		return
	}
	for {
		w := t.stack[len(t.stack)-1]
		t.stack = t.stack[:len(t.stack)-1]
		t.onStack[w] = false
		t.models[w].component = t.comp
		if w == v {
			break
		}
	}
	t.comp++
}

// objectish reports whether the values of s are objects. A model's answer is m.objectish. This
// function is for the schemas that are not models, and for working out that answer.
func (a *analyzer) objectish(s any, depth int) bool {
	sm, ok := s.(map[string]any)
	if !ok || depth > 32 {
		return false
	}
	if ref, ok := sm["$ref"].(string); ok {
		target, err := a.spec.lookup(ref)
		return err == nil && a.objectish(target, depth+1)
	}
	if v, ok := given(sm); ok {
		_, isObj := v.(map[string]any)
		return isObj
	}
	if _, ok := sm["allOf"]; ok {
		return true
	}
	if alt, _, _, ok := a.alternative(sm); ok {
		return a.objectish(alt, depth+1)
	}
	return schemaType(sm) == "object"
}

// isObjectish reports whether the values of s are objects. It reads the model's facts if s is
// a model, and otherwise calls objectish.
func (a *analyzer) isObjectish(s any) bool {
	if m := a.modelOf(s); m != nil {
		return m.objectish
	}
	return a.objectish(s, 0)
}

// modelOf returns the model that a schema is, if the schema is nothing but a reference to
// one.
func (a *analyzer) modelOf(s any) *model {
	ref, ok := obj(s)["$ref"].(string)
	if !ok {
		return nil
	}
	name, rest, ok := componentOf(ref)
	if !ok || rest != "" {
		return nil
	}
	return a.models[name]
}

// recordModel returns the model that a schema is, if the schema is a reference to a model
// whose values are objects.
func (a *analyzer) recordModel(s any) *model {
	if m := a.modelOf(s); m != nil && m.objectish {
		return m
	}
	return nil
}

// listModel returns the model that a schema is an array of.
func (a *analyzer) listModel(s any) *model {
	sm := obj(s)
	if schemaType(sm) != "array" {
		return nil
	}
	return a.recordModel(sm["items"])
}

// resolved follows a schema's $ref chain and returns the schema that the chain names.
func (a *analyzer) resolved(s any) any {
	for range 32 {
		ref, ok := obj(s)["$ref"].(string)
		if !ok {
			return s
		}
		next, err := a.spec.lookup(ref)
		if err != nil {
			return s
		}
		s = next
	}
	return s
}

// properties returns a schema's top-level fields, with the fields of allOf's branches merged
// in. A model's fields are m.props.
func (a *analyzer) properties(s any) map[string]any {
	out := map[string]any{}
	var walk func(any, int)
	walk = func(s any, depth int) {
		sm := obj(a.resolved(s))
		if sm == nil || depth > 16 {
			return
		}
		for _, sub := range asList(sm["allOf"]) {
			walk(sub, depth+1)
		}
		maps.Copy(out, obj(sm["properties"]))
	}
	walk(s, 0)
	return out
}

// marked reports whether a field's schema carries keyword (readOnly or writeOnly) as true, on
// the field itself or on the schema that it refers to.
func (a *analyzer) marked(s any, keyword string) bool {
	return obj(s)[keyword] == true || obj(a.resolved(s))[keyword] == true
}

// markedFields returns the sorted fields of props that are marked keyword.
func (a *analyzer) markedFields(props map[string]any, keyword string) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if a.marked(props[k], keyword) {
			out = append(out, k)
		}
	}
	return out
}

// withoutFields returns rec without fields. If rec had any of them, the result is a copy.
func withoutFields(rec map[string]any, fields []string) map[string]any {
	var out map[string]any
	for _, f := range fields {
		if _, ok := rec[f]; ok {
			if out == nil {
				out = copyMap(rec)
			}
			delete(out, f)
		}
	}
	if out == nil {
		return rec
	}
	return out
}

// givenRecord returns a record of the values that the spec gives a schema's fields, including
// nested records. It holds what a model's own examples say, without the drawn values that
// new() adds.
func (a *analyzer) givenRecord(s any, stack map[string]bool, depth int) map[string]any {
	rec := map[string]any{}
	if depth > 16 {
		return rec
	}
	if m := a.modelOf(s); m != nil {
		if stack[m.name] {
			return nil
		}
		stack[m.name] = true
		defer delete(stack, m.name)
	}
	props := a.propertiesOf(s)
	if whole, ok := given(obj(a.resolved(s))); ok {
		if m := obj(whole); m != nil {
			return withoutFields(copyMap(m), a.markedFields(props, "writeOnly"))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if a.marked(props[k], "writeOnly") {
			continue
		}
		sub := obj(a.resolved(props[k]))
		if v, ok := given(sub); ok {
			rec[k] = v
		} else if a.isObjectish(props[k]) {
			// A nested record replaces the whole of the model's own, because new() merges only
			// the top level. A nested record that lacks a field that its schema requires is left
			// to new().
			if nested := a.givenRecord(props[k], stack, depth+1); len(nested) > 0 && a.holdsRequired(props[k], nested) {
				rec[k] = nested
			}
		}
	}
	return rec
}

// propertiesOf returns the fields of s. It reads the model's facts if s is a model, and
// otherwise calls properties.
func (a *analyzer) propertiesOf(s any) map[string]any {
	if m := a.modelOf(s); m != nil {
		return m.props
	}
	return a.properties(s)
}

// holdsRequired reports whether rec has every field that schema s requires.
func (a *analyzer) holdsRequired(s any, rec map[string]any) bool {
	for _, r := range a.requiredOf(s) {
		if _, ok := rec[r]; !ok {
			return false
		}
	}
	return true
}
