package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
)

// value is an expression that a generated file holds, as analyze decides it. emit writes it as
// Jsonnet. uses reads from it what the file must bind. So neither one looks at the other's
// text.
type value interface {
	children() []value
}

// litValue is a JSON value. JSON is valid Jsonnet as it stands.
type litValue struct{ v any }

// codeValue is a fixed piece of Jsonnet, such as a name that the file binds or an expression
// over the request.
type codeValue struct{ text string }

// newValue calls a model's constructor.
type newValue struct {
	model  *model
	fields value
	seed   seed
}

// pickValue draws one of options.
type pickValue struct {
	seed    seed
	options []any
}

// betweenValue draws a whole number from lo to hi.
type betweenValue struct {
	seed   seed
	lo, hi int64
}

// formatValue is a number drawn into a string. format is a Jsonnet format string.
type formatValue struct {
	format string
	n      betweenValue
}

// labelValue is a number drawn after a prefix, which is the field's name. A value that went
// out then reads as where it came from.
type labelValue struct {
	prefix string
	n      betweenValue
}

type objectValue struct{ fields []objectField }

type objectField struct {
	name string
	v    value
}

// sumValue is allOf. It merges its parts with +.
type sumValue struct{ parts []value }

// scaledValue is a whole number drawn and multiplied by a step, which gives a multiple of
// multipleOf.
type scaledValue struct {
	n    betweenValue
	step int64
}

// arrayValue is an array of drawn items. It has one item unless the schema asks for more.
type arrayValue struct{ items []value }

// listValue is an example's array, written with one element on each line.
type listValue struct{ items []value }

// stringValue is a value written as the string that it prints as, such as a drawn number in
// a header.
type stringValue struct{ v value }

// jsonTextValue is a value as the JSON text that it is written as. An example is the data of a
// server-sent event that is given as JSON. With seq set, it is an item of a JSON text
// sequence, framed as RFC 7464 frames one.
type jsonTextValue struct {
	v   value
	seq bool
}

// recordsValue is a model's records from data/. If filters has any, the query parameters that
// they name filter the records.
type recordsValue struct {
	model   *model
	filters []listFilter
	stored  bool        // read from the store as it is now, not from data/
	store   string      // the store collection, if stored
	parents []parentKey // for a nested collection: only the records under the path's parents
	sort    *sortPlan   // the order a query parameter asks for, or nil
}

// wrappedValue is a record, or a list of records, inside the object that the spec wraps it in.
// outer is drawn as any response is. inner goes at path. Each of meta's fields says what the
// page is.
type wrappedValue struct {
	outer value
	path  []string
	inner value
	meta  []metaField
}

// locationValue is a Location: the path of the record that an id names, below the request's
// own path.
type locationValue struct{ id value }

// fieldsValue is the fields of the request's body as a record takes them. It leaves out the
// fields in ignore. It takes the fields from the object at the path at inside the body. It
// leaves out each field in unset where the field is null.
type fieldsValue struct{ ignore, at, unset []string }

// keyedValue is a response that names a record by its key and says nothing else about it, such
// as { id, deleted: true }. outer is drawn as any response is, with the key of the record from.
type keyedValue struct {
	outer value
	key   string
	from  string // the local that the record is bound to
}

func (litValue) children() []value      { return nil }
func (codeValue) children() []value     { return nil }
func (v newValue) children() []value    { return []value{v.fields} }
func (pickValue) children() []value     { return nil }
func (betweenValue) children() []value  { return nil }
func (v formatValue) children() []value { return []value{v.n} }
func (v labelValue) children() []value  { return []value{v.n} }
func (v objectValue) children() []value {
	out := make([]value, len(v.fields))
	for i, f := range v.fields {
		out[i] = f.v
	}
	return out
}
func (v sumValue) children() []value      { return v.parts }
func (v arrayValue) children() []value    { return v.items }
func (v scaledValue) children() []value   { return []value{v.n} }
func (v listValue) children() []value     { return v.items }
func (v recordsValue) children() []value  { return []value{recordOf(v.model)} }
func (v wrappedValue) children() []value  { return []value{v.outer, v.inner} }
func (v keyedValue) children() []value    { return []value{v.outer} }
func (fieldsValue) children() []value     { return nil }
func (v locationValue) children() []value { return []value{v.id} }
func (v stringValue) children() []value   { return []value{v.v} }
func (v jsonTextValue) children() []value { return []value{v.v} }

var (
	nullValue  = litValue{nil}
	emptyValue = litValue{map[string]any{}}
)

// seed is the expression that a value is drawn from. It is root, which is the model's seed
// parameter or 0 in a route, derived once for each step of path, so that two fields of one
// record do not move together.
type seed struct {
	root string
	path []int
}

var (
	modelSeed = seed{root: "seed"}
	routeSeed = seed{root: "0"}
)

// zero reports whether s is the seed that a call leaves out: Pet.new() rather than
// Pet.new({}, 0).
func (s seed) zero() bool { return s.root == "0" && len(s.path) == 0 }

func (s seed) derive(i int) seed { return seed{root: s.root, path: append(slices.Clip(s.path), i)} }

func (s seed) String() string {
	out := s.root
	for _, i := range s.path {
		out = fmt.Sprintf("rand.derive(%s, %d)", out, i)
	}
	return out
}

// uses is what a file must bind for the values it holds: the models that the values call, and
// whether the file draws with liar/rand.libsonnet.
type uses struct {
	models map[string]*model
	rand   *bool
}

func newUses() uses { return uses{models: map[string]*model{}, rand: new(bool)} }

func (u uses) add(v value) {
	switch v := v.(type) {
	case newValue:
		u.models[v.model.name] = v.model
		if len(v.seed.path) > 0 {
			*u.rand = true
		}
	case pickValue, betweenValue:
		*u.rand = true
	}
	for _, c := range v.children() {
		u.add(c)
	}
}

// drawer decides the value of a schema: the spec's own value where it gives one, or else one
// drawn from a seed. self is the model being written, or nil in a route file. Inside a model,
// a reference that leads back to the model is a cycle. The drawer leaves it out and does not
// recurse forever.
type drawer struct {
	a    *analyzer
	self *model
	// defaultFirst puts a declared default before the example, where a value is given. This
	// is the order that a create uses to fill in what a record requires. A default is what a
	// spec says the server sets when a field is absent. An example only shows one.
	defaultFirst bool
}

// given returns the value that the spec gives schema sm. The order is const, an example, then
// a default. If d.defaultFirst is set, the order is const, then a default of the schema's own
// type, then the example.
func (d drawer) given(sm map[string]any) (any, bool) {
	if d.defaultFirst {
		if v, ok := sm["const"]; ok {
			return v, true
		}
		if v, ok := sm["default"]; ok {
			if defaultFits(sm, v) {
				return v, true
			}
			// A default that the schema refuses is not a value to store.
			sm = withoutKey(sm, "default")
		}
	}
	return given(sm)
}

func withoutKey(m map[string]any, key string) map[string]any {
	out := copyMap(m)
	delete(out, key)
	return out
}

// value returns a value of schema s, drawn from sd. ok is false if s is a reference back to
// the model being written, which the caller leaves out.
func (d drawer) value(s any, sd seed, name string, depth int) (value, bool) {
	sm, isMap := s.(map[string]any)
	if !isMap || depth > 32 {
		return nullValue, true
	}
	if ref, ok := sm["$ref"].(string); ok {
		return d.ref(ref, sd, name, depth)
	}
	if v, ok := d.given(sm); ok {
		return litValue{v}, true
	}
	if enum, ok := sm["enum"].([]any); ok && len(enum) > 0 {
		if len(enum) == 1 {
			return litValue{enum[0]}, true
		}
		return pickValue{sd, enum}, true
	}
	if all, ok := sm["allOf"].([]any); ok && len(all) > 0 {
		v := d.allOf(all, sd, name, depth)
		// Fields declared beside allOf belong to the schema too. For example, SelfLink is
		// allOf Link, and requires the rel that it declares itself.
		if len(obj(sm["properties"])) > 0 {
			rest := copyMap(sm)
			delete(rest, "allOf")
			if sum, ok := v.(sumValue); ok {
				return sumValue{append(sum.parts, d.object(rest, sd, depth))}, true
			}
			return sumValue{[]value{v, d.object(rest, sd, depth)}}, true
		}
		return v, true
	}
	if alt, prop, choice, ok := d.a.alternative(sm); ok {
		if prop == "" {
			return d.value(alt, sd, name, depth+1)
		}
		return d.chosen(alt, prop, choice, sd, name, depth)
	}
	return d.typed(sm, sd, name, depth)
}

// chosen returns a value of the alternative alt, with the discriminator property prop set to
// is, the value that chooses alt.
func (d drawer) chosen(alt any, prop, is string, sd seed, name string, depth int) (value, bool) {
	v, ok := d.value(alt, sd, name, depth+1)
	if !ok {
		return v, ok
	}
	holds := objectValue{[]objectField{{prop, litValue{is}}}}
	if nv, isNew := v.(newValue); isNew && isEmptyObject(nv.fields) {
		nv.fields = holds
		return nv, true
	}
	return sumValue{[]value{v, holds}}, true
}

// ref returns the value that a reference names: a call to its model's constructor, or the
// value of whatever else in the spec the reference points at.
func (d drawer) ref(ref string, sd seed, name string, depth int) (value, bool) {
	if mname, rest, ok := componentOf(ref); ok && rest == "" {
		m := d.a.models[mname]
		if m == nil {
			return nullValue, true
		}
		if d.self != nil && d.self.component == m.component {
			return nil, false
		}
		// A model whose values are not objects takes null for "draw one". Its new() hands back
		// any other fields as the value, so {} would be served as the value itself.
		if !m.objectish {
			return newValue{m, nullValue, sd}, true
		}
		return newValue{m, emptyValue, sd}, true
	}
	target, err := d.a.spec.lookup(ref)
	if err != nil {
		return nullValue, true
	}
	return d.value(target, sd, name, depth+1)
}

func (d drawer) allOf(all []any, sd seed, name string, depth int) value {
	var parts []value
	for _, sub := range all {
		// A branch that says nothing about the value, only a description, draws null. Null
		// cannot be added to the other parts.
		if v, ok := d.value(sub, sd, name, depth+1); ok && v != nullValue {
			parts = append(parts, v)
		}
	}
	if len(parts) == 0 {
		return emptyValue
	}
	return sumValue{parts}
}

func (d drawer) typed(sm map[string]any, sd seed, name string, depth int) (value, bool) {
	switch schemaType(sm) {
	case "object":
		return d.object(sm, sd, depth), true
	case "array":
		return d.array(sm, sd, name, depth), true
	case "integer", "number":
		return numberValue(sm, sd), true
	case "boolean":
		return pickValue{sd, []any{true, false}}, true
	case "string":
		return drawString(sm, sd, name), true
	}
	return nullValue, true
}

// array returns an array value with as many items as minItems asks for, one item if it asks
// for none, and no items if maxItems allows none. The first item is drawn from the array's own
// seed. Each other item is drawn from a seed of its own. If uniqueItems asks for items that
// differ, and the item schema has only a few values (an enum or a boolean), array takes them
// in turn instead of drawing.
func (d drawer) array(sm map[string]any, sd seed, name string, depth int) value {
	n := 1
	if least, ok := number(sm["minItems"]); ok && least > 1 {
		n = int(least)
	}
	if most, ok := number(sm["maxItems"]); ok && int(most) < n {
		n = max(int(most), 0)
	}
	if n == 0 {
		return litValue{[]any{}}
	}
	if unique, _ := sm["uniqueItems"].(bool); unique && n > 1 {
		item := obj(d.a.resolved(sm["items"]))
		options := asList(item["enum"])
		if schemaType(item) == "boolean" && options == nil {
			options = []any{true, false}
		}
		if len(options) > 0 {
			return litValue{options[:min(n, len(options))]}
		}
	}
	out := arrayValue{items: make([]value, n)}
	for i := range n {
		isd := sd
		if i > 0 {
			isd = sd.derive(i)
		}
		item, ok := d.value(sm["items"], isd, name, depth+1)
		if !ok {
			return litValue{[]any{}}
		}
		out.items[i] = item
	}
	return out
}

// object draws each field from a seed of its own. It leaves out a field that refers back to
// the model being written, or makes the field null if the schema requires it. An object with
// no fields but an additionalProperties schema is a map, and gets one entry of it.
func (d drawer) object(s map[string]any, sd seed, depth int) value {
	props := obj(s["properties"])
	if len(props) == 0 {
		if ap := obj(s["additionalProperties"]); ap != nil {
			if v, ok := d.value(ap, sd.derive(1), mapKey, depth+1); ok {
				return objectValue{[]objectField{{mapKey, v}}}
			}
		}
		return emptyValue
	}
	required := map[string]bool{}
	for _, r := range asList(s["required"]) {
		required[str(r)] = true
	}
	var out objectValue
	for i, k := range slices.Sorted(maps.Keys(props)) {
		// A writeOnly field is for a client to send, and no value that the mock serves holds
		// one.
		if d.a.marked(props[k], "writeOnly") {
			continue
		}
		v, ok := d.value(props[k], sd.derive(i+1), k, depth+1)
		if !ok {
			if !required[k] {
				continue
			}
			v = nullValue
		}
		out.fields = append(out.fields, objectField{k, v})
	}
	return out
}

// mapKey is the key of the one entry that a map is drawn with. It is the name that Swagger UI
// gives it.
const mapKey = "additionalProp1"

// drawString returns a string for s's pattern or format, or else the field's name and a
// number, as long as minLength and maxLength allow. If a fixed string can be found for a
// pattern, the value is that string. If none can, the value is drawn as if there were no
// pattern, and the import warns (patternWarnings).
func drawString(s map[string]any, sd seed, name string) value {
	lo, hi := lengths(s)
	if p := str(s["pattern"]); p != "" {
		if v, ok := patternString(p, lo, hi); ok {
			return litValue{v}
		}
	}
	if w, ok := formatWidths[str(s["format"])]; ok && (!fits(w[0], lo, hi) || !fits(w[1], lo, hi)) {
		return sizedLabel(cmp.Or(name, "string")+"-", sd, lo, hi)
	}
	n := func(lo, hi int64) betweenValue { return betweenValue{sd, lo, hi} }
	switch str(s["format"]) {
	case "date-time":
		return formatValue{"2025-01-%02dT12:00:00Z", n(1, 28)}
	case "date":
		return formatValue{"2025-01-%02d", n(1, 28)}
	case "uuid":
		return formatValue{"00000000-0000-4000-8000-%012d", n(0, 999999)}
	case "email":
		return formatValue{"user%d@example.com", n(1, 1000)}
	case "uri", "url":
		return formatValue{"https://example.com/%d", n(1, 1000)}
	}
	return sizedLabel(cmp.Or(name, "string")+"-", sd, lo, hi)
}

// given returns the value that the spec itself gives a schema, if any: const, an example, or
// a default.
func given(s map[string]any) (any, bool) {
	if v, ok := s["const"]; ok {
		return v, true
	}
	if v, ok := s["example"]; ok {
		return v, true
	}
	if list, ok := s["examples"].([]any); ok && len(list) > 0 {
		return list[0], true
	}
	if v, ok := s["default"]; ok {
		return v, true
	}
	return nil, false
}

func schemaType(s map[string]any) string {
	switch t := s["type"].(type) {
	case string:
		return t
	case []any:
		for _, e := range t {
			if e != "null" {
				return str(e)
			}
		}
		return "null"
	}
	switch {
	case s["properties"] != nil, s["additionalProperties"] != nil:
		return "object"
	case s["items"] != nil:
		return "array"
	}
	return ""
}

// bounds returns the integer range that a generated number is drawn from: the schema's own
// range, or 1..1000 if it has none.
func bounds(s map[string]any) (lo, hi int64) {
	lo, hi = 1, 1000
	minV, hasMin := number(s["minimum"])
	maxV, hasMax := number(s["maximum"])
	if v, ok := number(s["exclusiveMinimum"]); ok {
		minV, hasMin = math.Floor(v)+1, true
	} else if b, _ := s["exclusiveMinimum"].(bool); b && hasMin {
		minV = math.Floor(minV) + 1
	}
	if v, ok := number(s["exclusiveMaximum"]); ok {
		maxV, hasMax = math.Ceil(v)-1, true
	} else if b, _ := s["exclusiveMaximum"].(bool); b && hasMax {
		maxV = math.Ceil(maxV) - 1
	}
	if hasMin {
		lo = saturatingInt64(math.Ceil(minV))
		hi = lo + 999
	}
	if hasMax {
		hi = saturatingInt64(math.Floor(maxV))
		if !hasMin {
			lo = min(1, hi)
		}
	}
	if lo > hi {
		hi = lo
	}
	// rand.between draws from a span of at most 2^53, and an int64 schema's bounds can be
	// wider. A value near lo satisfies the schema as well as any other value.
	if hi-lo > 1<<52 || hi-lo < 0 {
		hi = lo + 999
	}
	return lo, hi
}

// saturatingInt64 returns f, a whole number, as an int64, clamped to the int64 range. The Go
// spec leaves a plain conversion of a float64 outside that range to the platform. arm64
// saturates and amd64 gives MinInt64. So an int64 schema's maximum (9223372036854775807, which
// a float64 rounds up to 2^63) would wrap below its minimum on one platform and not on the
// other.
func saturatingInt64(f float64) int64 {
	switch {
	case f >= math.MaxInt64: // math.MaxInt64 as a float64 is 2^63, one past the range
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

func number(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}
