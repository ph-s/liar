package openapi

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// opPlan describes how a GET answers from its model's records in data/<Model>.json. It
// answers as a list, filtered by the query parameters named like a field, or as the one
// record whose field matches a path parameter.
type opPlan struct {
	model   *model
	list    bool
	filters []listFilter // list: the query parameters that filter, each a field of the model
	sort    *sortPlan    // list: the query parameter that orders it, or nil
	// unsorted is a list's query parameter that is named like a sort and that liar does not
	// apply, or "".
	unsorted string
	page     *pagePlan // list: how it pages, or nil for every record at once
	field    string    // lookup: the record field the path parameter is matched against
	param    string    // lookup: the path parameter, as liar's router names it
	// wrap is the field path from the top of the response to the records, or to the record,
	// when the spec wraps them, as in { data: [...] } or _embedded.pets. It is nil when the
	// response is the records themselves. outer is then the wrapper's schema, drawn as any
	// response is. meta lists the wrapper's fields that say something about the page.
	wrap  []string
	outer any
	meta  []metaField
}

// recordSet is one data/ file: a model's seed records, the fields that a lookup finds one
// by, and the fields that name another model's record.
type recordSet struct {
	model   *model
	records []any
	keys    []string
	refs    map[string]recordRef
	schema  bundle // what the check validates each record against
}

// recordRef is a field of a record that names another record. For example, petId on an Order
// names the Pet whose id it is, each value in petIds names one, and parentId on a Category
// names another Category.
type recordRef struct {
	model string // the model that the field names, which has records
	field string // the field of that model that the value is matched against
	list  bool   // the field is a list of such values
}

// planRecords decides which GETs answer from records, and what each model's records start
// as: the spec's own examples of it, else one record made from its fields' examples.
func (a *analyzer) planRecords(entries []pathEntry) error {
	examples := map[string][]any{}
	keys := map[string]map[string]bool{} // model -> the fields a lookup matches
	for _, e := range entries {
		if e.why != "" {
			continue
		}
		for _, method := range e.methods {
			op := e.op(method)
			if err := a.collectExamples(e.path, method, op, examples); err != nil {
				return err
			}
			if method != "get" {
				continue
			}
			if err := a.noteGet(e, op, keys); err != nil {
				return err
			}
		}
	}
	a.records.examples = examples
	for name := range a.records.byModel {
		a.records.byModel[name] = a.seedRecords(a.models[name], examples[name], slices.Sorted(maps.Keys(keys[name])))
		a.records.keys[name] = slices.Sorted(maps.Keys(keys[name]))
	}
	a.linkRecords()
	return nil
}

// noteGet plans how e's GET, op, answers from records, and notes the plan if it does.
func (a *analyzer) noteGet(e pathEntry, op map[string]any, keys map[string]map[string]bool) error {
	plan, err := a.planGet(e.item, op, e.pattern)
	if err != nil {
		return fmt.Errorf("paths.%s.get: %w", e.path, err)
	}
	if plan != nil {
		a.notePlan("get "+e.path, plan, keys)
	}
	return nil
}

func (a *analyzer) notePlan(key string, plan *opPlan, keys map[string]map[string]bool) {
	a.records.plans[key] = plan
	if !plan.list {
		if keys[plan.model.name] == nil {
			keys[plan.model.name] = map[string]bool{}
		}
		keys[plan.model.name][plan.field] = true
	}
	a.records.byModel[plan.model.name] = nil
}

// collectExamples adds the records that an operation's 2xx examples hold to examples, by
// model. An example holds a record of the model, or a list of such records.
func (a *analyzer) collectExamples(path, method string, op map[string]any, examples map[string][]any) error {
	responses := obj(op["responses"])
	for _, code := range slices.Sorted(maps.Keys(responses)) {
		if !strings.HasPrefix(code, "2") {
			continue
		}
		resp, err := a.spec.deref(responses[code])
		if err != nil {
			return fmt.Errorf("paths.%s.%s.responses.%s: %w", path, method, code, err)
		}
		_, media, isJSON := pickMedia(obj(resp["content"]))
		ex, has := exampleOf(a.spec, media, isJSON)
		if !isJSON || !has {
			continue
		}
		schema := media["schema"]
		if m := a.recordModel(schema); m != nil {
			addExamples(examples, m, ex)
		} else if m := a.listModel(schema); m != nil {
			addExamples(examples, m, asList(ex)...)
		}
		// A wrapped example holds its records inside the wrapper, at the path wrap names.
		if m, wrap := a.listIn(schema); m != nil && wrap != nil {
			addExamples(examples, m, asList(fieldAt(ex, wrap))...)
		} else if m, wrap := a.recordIn(schema); m != nil && wrap != nil {
			addExamples(examples, m, fieldAt(ex, wrap))
		}
	}
	return nil
}

// addExamples adds each of values that is an object to m's examples, because a record is an
// object.
func addExamples(examples map[string][]any, m *model, values ...any) {
	for _, v := range values {
		if obj(v) != nil {
			examples[m.name] = append(examples[m.name], v)
		}
	}
}

// fieldAt returns the value at path inside v, or nil.
func fieldAt(v any, path []string) any {
	for _, p := range path {
		v = obj(v)[p]
	}
	return v
}

// seedRecords returns a model's records for data/. These are its examples, one for each key.
// If there are none, they are one record of the values its schema gives, with a key wherever
// a lookup needs one.
func (a *analyzer) seedRecords(m *model, examples []any, keys []string) []any {
	if recs := dedupe(examples, keys); len(recs) > 0 {
		for i, r := range recs {
			recs[i] = withoutFields(obj(r), m.writeOnly)
		}
		return recs
	}
	rec := a.givenRecord(m.schema, map[string]bool{}, 0)
	for _, field := range keys {
		if _, ok := rec[field]; !ok {
			rec[field] = keyValue(m.props[field], m.name)
		}
	}
	return []any{rec}
}

// linkRecords finds, for each model with records, the fields that name another model's
// record. It makes the seed records agree with them. A reference that names no seed record
// is given the key of the first one, so a fresh import reports no dangling reference.
func (a *analyzer) linkRecords() {
	for _, name := range slices.Sorted(maps.Keys(a.records.byModel)) {
		refs := a.recordRefs(a.models[name])
		if len(refs) == 0 {
			continue
		}
		a.records.refs[name] = refs
		recs := a.records.byModel[name]
		for i, r := range recs {
			if rec := obj(r); rec != nil {
				// Copy the record, because a seed record can be the spec's own example, which a
				// route may also write.
				recs[i] = a.linkRecord(copyMap(rec), refs)
			}
		}
	}
}

// linkRecord gives each field of rec in refs that names no seed record a key that does, and
// returns rec.
func (a *analyzer) linkRecord(rec map[string]any, refs map[string]recordRef) map[string]any {
	for _, field := range slices.Sorted(maps.Keys(refs)) {
		targets := a.keyValues(refs[field])
		if len(targets) == 0 {
			continue
		}
		v, ok := rec[field]
		switch {
		case !refs[field].list:
			if !containsJSON(targets, v) {
				rec[field] = targets[0]
			}
		case !ok:
			// Treat a missing list as a scalar is treated. The model's own value would be served,
			// and it names nothing in the seed records.
			rec[field] = []any{targets[0]}
		default:
			if elems := linkedList(asList(v), targets); elems != nil {
				rec[field] = elems
			}
		}
	}
	return rec
}

// linkedList returns a copy of elems in which each element that names no record is given the
// next of targets in turn. A list of distinct ids then stays distinct while there are enough
// keys.
func linkedList(elems, targets []any) []any {
	out := slices.Clone(elems)
	next := 0
	for i, v := range out {
		if !containsJSON(targets, v) {
			out[i] = targets[next%len(targets)]
			next++
		}
	}
	return out
}

// namedRef returns the record that a field of m names by x-liar-ref on its schema. The value
// "User.username" names a record of User by its username. The value "User" names one by its
// key. The value false means none, where the name alone would say one. named is false if the
// field has no x-liar-ref, and then the names decide. A value that names no model with
// records, or no field of one, gets a warning and names none. Rejected: reading a reference
// from a description, which says one in words that no rule reads.
func (a *analyzer) namedRef(m *model, field string) (ref *recordRef, named bool) {
	raw, resolved := obj(m.props[field]), obj(a.resolved(m.props[field]))
	v, ok := raw["x-liar-ref"]
	if !ok {
		v, ok = resolved["x-liar-ref"]
	}
	if !ok {
		return nil, false
	}
	at := pointer("components", "schemas", m.name, "properties", field, "x-liar-ref")
	target, ok := v.(string)
	if !ok {
		if v != false {
			a.warn(Warning{Pointer: at, Op: m.name + "." + field, Msg: "x-liar-ref is a model's name, Model.field, or false"})
		}
		return nil, true
	}
	t, f, _ := strings.Cut(target, ".")
	if _, has := a.records.byModel[t]; !has || a.models[t] == nil {
		a.warn(Warning{Pointer: at, Op: m.name + "." + field, Msg: "x-liar-ref names " + t + ", which is no model with records in data/"})
		return nil, true
	}
	if f == "" {
		if keys := a.records.keys[t]; len(keys) > 0 {
			f = keys[0]
		} else {
			f = "id"
		}
	}
	if a.models[t].props[f] == nil {
		a.warn(Warning{Pointer: at, Op: m.name + "." + field, Msg: "x-liar-ref names " + t + "." + f + ", which is no field of " + t})
		return nil, true
	}
	list := schemaType(resolved) == "array"
	return &recordRef{model: t, field: f, list: list}, true
}

// recordRefs returns the fields of m that name a record of a model with records. It uses the
// rule by which a path parameter names a field: the model's name, then one of its fields. The
// longest model name that fits wins, so petTypeId names a PetType before a Pet. A scalar
// field names one record. A list of scalars named in the plural (petIds) names one record
// for each value. A field that names a record of m itself is spelt parent and one of m's
// fields (parentId). The name of m and one of its fields would as often match m's own key
// under another name.
func (a *analyzer) recordRefs(m *model) map[string]recordRef {
	targets := make([]string, 0, len(a.records.byModel))
	for name := range a.records.byModel {
		if name != m.name {
			targets = append(targets, name)
		}
	}
	slices.SortFunc(targets, func(x, y string) int {
		return cmp.Or(cmp.Compare(len(y), len(x)), cmp.Compare(x, y))
	})
	out := map[string]recordRef{}
	for _, field := range slices.Sorted(maps.Keys(m.props)) {
		if ref, named := a.namedRef(m, field); named {
			if ref != nil {
				out[field] = *ref
			}
			continue
		}
		if ref, ok := a.refByName(m, field, targets); ok {
			out[field] = ref
		}
	}
	return out
}

// refByName returns the record that field of m names, by the naming rule that recordRefs
// describes, among targets. targets are the models with records, longest name first.
func (a *analyzer) refByName(m *model, field string, targets []string) (recordRef, bool) {
	sm := obj(a.resolved(m.props[field]))
	name := field
	list := false
	if schemaType(sm) == "array" {
		// petIds names what petId would, once for each element.
		sm, list = obj(a.resolved(sm["items"])), true
		name = strings.TrimSuffix(strings.TrimSuffix(field, "s"), "S")
		if name == field {
			return recordRef{}, false
		}
	}
	switch schemaType(sm) {
	case "string", "integer", "number":
	default:
		return recordRef{}, false
	}
	if named := prefixField(m.props, name, "parent"); named != "" && named != field {
		return recordRef{model: m.name, field: named, list: list}, true
	}
	for _, t := range targets {
		if named := prefixField(a.models[t].props, name, t); named != "" {
			return recordRef{model: t, field: named, list: list}, true
		}
	}
	return recordRef{}, false
}

// containsJSON reports whether list holds a value that encodes as v does. It avoids ==,
// which panics on a map. A seed record's field can hold any JSON that its spec's example
// gave it.
func containsJSON(list []any, v any) bool {
	want, _ := json.Marshal(v)
	for _, e := range list {
		if got, _ := json.Marshal(e); string(got) == string(want) {
			return true
		}
	}
	return false
}

// keyValues returns the values that ref's field holds in its model's seed records.
func (a *analyzer) keyValues(ref recordRef) []any {
	var out []any
	for _, r := range a.records.byModel[ref.model] {
		if v, ok := obj(r)[ref.field]; ok && v != nil {
			out = append(out, v)
		}
	}
	return out
}

// planGet returns the plan for one GET, or nil if it answers as any other operation does. A
// response that is a list or a record of a model, or one that wraps them, answers from its
// records. A wrapped list does so only at a collection path, the parent of an item path.
// Elsewhere, an object with a list in it is as likely to be a record with a list field.
func (a *analyzer) planGet(item, op map[string]any, pattern string) (*opPlan, error) {
	rs, err := a.declaredResponses(op)
	if err != nil {
		return nil, err
	}
	var resp map[string]any
	for _, r := range rs.list {
		if r.key == rs.dflt {
			resp = r.resp
		}
	}
	_, media, isJSON := pickMedia(obj(resp["content"]))
	if !isJSON {
		return nil, nil
	}
	params, err := a.parameters(item, op)
	if err != nil {
		return nil, err
	}
	schema := media["schema"]
	if m := a.listModel(schema); m != nil {
		return a.listPlan(m, params, nil, nil), nil
	}
	if m := a.recordModel(schema); m != nil {
		if plan := a.lookupPlan(m, item, params, pattern); plan != nil {
			return plan, nil
		}
	}
	if a.collections[pattern] {
		if m, wrap := a.listIn(schema); m != nil {
			return a.listPlan(m, params, wrap, schema), nil
		}
	}
	// Of the records that a wrapper holds, use the one whose key the path names. JSON:API's
	// { data, links } holds two, and only data has an id.
	var found *opPlan
	for _, c := range a.wrappedRecords(schema) {
		if plan := a.lookupPlan(c.m, item, params, pattern); plan != nil {
			if found != nil {
				return nil, nil
			}
			plan.wrap, plan.outer = c.path, schema
			found = plan
		}
	}
	return found, nil
}

// listIn returns the model that a response lists inside a wrapper object, and the field path
// to the list. The list is the one field of the object that is a list of a model
// ({ data: [...] }), or the one list inside its _embedded object (HAL). A model listed bare
// has no path.
func (a *analyzer) listIn(s any) (*model, []string) {
	if m := a.listModel(s); m != nil {
		return m, nil
	}
	props := a.properties(s)
	var found *model
	var path []string
	n := 0
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if m := a.listModel(a.resolved(props[name])); m != nil {
			found, path = m, []string{name}
			n++
			continue
		}
		if name == "_embedded" {
			inner := a.properties(props[name])
			for _, in := range slices.Sorted(maps.Keys(inner)) {
				if m := a.listModel(a.resolved(inner[in])); m != nil {
					found, path = m, []string{name, in}
					n++
				}
			}
		}
	}
	if n != 1 {
		return nil, nil
	}
	return found, path
}

// recordIn returns the model that a response answers one record of: the schema's own, or
// the record inside it that wrappedRecord finds.
func (a *analyzer) recordIn(s any) (*model, []string) {
	if m := a.recordModel(s); m != nil {
		return m, nil
	}
	return a.wrappedRecord(s)
}

// wrappedRecord returns the record that a wrapper object holds, and the field path to it.
// The record is the wrapper's one field that is a record of a model ({ data: {...} }). The
// wrapper may be a model of its own (TaskEnvelope).
func (a *analyzer) wrappedRecord(s any) (*model, []string) {
	props := a.properties(s)
	var found *model
	var path []string
	n := 0
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if m := a.recordModel(props[name]); m != nil {
			found, path = m, []string{name}
			n++
		}
	}
	if n != 1 {
		return nil, nil
	}
	return found, path
}

// wrappedCandidate is a record that a wrapper object holds, and the field path to it.
type wrappedCandidate struct {
	m    *model
	path []string
}

// wrappedRecords returns the records that a wrapper object holds, one for each field that is
// a record of a model.
func (a *analyzer) wrappedRecords(s any) []wrappedCandidate {
	props := a.properties(s)
	var out []wrappedCandidate
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if m := a.recordModel(props[name]); m != nil {
			out = append(out, wrappedCandidate{m, []string{name}})
		}
	}
	return out
}

// recordAt returns where a response holds a record of m: nil for the response itself, or the
// field path of a wrapper's record. The bool is false if the response holds none.
func (a *analyzer) recordAt(s any, m *model) ([]string, bool) {
	if a.recordModel(s) == m {
		return nil, true
	}
	var found []string
	for _, c := range a.wrappedRecords(s) {
		if c.m == m {
			if found != nil {
				return nil, false
			}
			found = c.path
		}
	}
	return found, found != nil
}

// listFilter is a query parameter that filters a list: the field of the same name holds one
// of the values it sends. An array parameter sends several values, as repeated keys
// (explode) or as one value split at delimiter.
type listFilter struct {
	name      string
	array     bool
	explode   bool
	delimiter string
}

// sortPlan orders a list by a query parameter. Each value of the parameter names a field of
// the listed model, ascending, or descending after '-'. key is the field that orders a tie,
// ascending. It is set once the stateful resources are known, because a store's key is the
// one.
type sortPlan struct {
	param string
	dflt  string // the order when the request asks for none; "" keeps the order of the records
	key   string
}

// sortNames lists the names a sort parameter goes by, compared as normName leaves them. The
// name order alone is left out, because it is as often a direction (asc, desc) as a sort.
var sortNames = []string{"sort", "sortby", "orderby", "ordering"}

// directionWords lists the values of a parameter that says which way a sort goes.
var directionWords = []string{"asc", "desc", "ascending", "descending"}

// planSort returns how a list of m is ordered by params: the sort parameter applied, or the
// name of one that liar does not apply. A parameter is applied only if two conditions hold.
// Every value of its enum is a field of m with one scalar type that is never null, or '-'
// and such a field. No other parameter says which way it goes. Sorting one way while a
// direction asks for the other would look done and not be. taken are the parameters already
// read as a page or a filter.
func (a *analyzer) planSort(m *model, params []map[string]any, taken map[string]bool) (*sortPlan, string) {
	var name string
	var schema map[string]any
	direction := false
	for _, prm := range params {
		n := str(prm["name"])
		if str(prm["in"]) != "query" || taken[n] {
			continue
		}
		sm := obj(a.resolved(prm["schema"]))
		if name == "" && slices.Contains(sortNames, normName(n)) {
			name, schema = n, sm
			continue
		}
		enum := asList(sm["enum"])
		direction = direction || len(enum) > 0 && !slices.ContainsFunc(enum, func(v any) bool {
			return !slices.Contains(directionWords, strings.ToLower(str(v)))
		})
	}
	if name == "" {
		return nil, ""
	}
	enum := asList(schema["enum"])
	if t := schemaType(schema); direction || t != "string" && t != "" || len(enum) == 0 || slices.ContainsFunc(enum, func(v any) bool { return !a.sortable(m, v) }) {
		return nil, name
	}
	p := &sortPlan{param: name}
	if d, ok := schema["default"].(string); ok && slices.Contains(enum, any(d)) {
		p.dflt = d
	}
	return p, ""
}

// sortable reports whether v, a value of a sort parameter, names a field of m that orders
// its records. The field must be served, of one scalar type, and never null, because null
// sorts against nothing.
func (a *analyzer) sortable(m *model, v any) bool {
	f, ok := v.(string)
	if !ok {
		return false
	}
	f = strings.TrimPrefix(f, "-")
	if m.props[f] == nil || slices.Contains(m.writeOnly, f) {
		return false
	}
	ps := obj(a.resolved(m.props[f]))
	switch schemaType(ps) {
	case "string", "integer", "number", "boolean":
		return !nullable(ps)
	}
	return false
}

// listPlan returns the plan that answers a list of m's records. Each query parameter that
// names a field of m and holds a scalar or an array of them filters the list. The parameters
// named like a page page it. wrap and outer are the wrapper the spec lists the records in,
// if any.
func (a *analyzer) listPlan(m *model, params []map[string]any, wrap []string, outer any) *opPlan {
	plan := &opPlan{model: m, list: true, wrap: wrap, outer: outer}
	var paging map[string]bool
	plan.page, paging = a.planPage(params)
	if outer != nil {
		plan.meta = a.metaFields(outer, wrap, plan.page)
	}
	scalar := func(s any) bool {
		switch schemaType(obj(a.resolved(s))) {
		case "string", "integer", "number", "boolean":
			return true
		}
		return false
	}
	for _, prm := range params {
		name := str(prm["name"])
		if str(prm["in"]) != "query" || m.props[name] == nil || paging[name] {
			continue
		}
		sm := obj(a.resolved(prm["schema"]))
		if !a.canFilter(sm, m.props[name]) {
			continue
		}
		switch {
		case scalar(sm):
			plan.filters = append(plan.filters, listFilter{name: name})
		case schemaType(sm) == "array" && scalar(sm["items"]):
			f := listFilter{name: name, array: true}
			f.explode, f.delimiter = arrayStyle(prm)
			plan.filters = append(plan.filters, f)
		}
	}
	taken := maps.Clone(paging)
	for _, f := range plan.filters {
		taken[f.name] = true
	}
	plan.sort, plan.unsorted = a.planSort(m, params, taken)
	return plan
}

// canFilter reports whether a query parameter of schema sm can filter a list on field, the
// field of the same name. As a filter, a parameter that sends no value the field holds answers
// every request that sends it with no records. So a parameter whose enum lists no value the field
// can hold is no filter. Nor is one whose enum lists only the ways a sort goes, such as order
// with asc and desc, unless the field's enum lists them too: a direction is no record's value.
// A parameter without an enum is a filter, as before: a spec often types a query parameter as a
// string where the field is a number, and liar compares them as text.
func (a *analyzer) canFilter(sm map[string]any, field any) bool {
	fs := obj(a.resolved(field))
	if schemaType(sm) == "array" {
		sm = obj(a.resolved(sm["items"]))
	}
	if schemaType(fs) == "array" {
		fs = obj(a.resolved(fs["items"]))
	}
	enum := asList(sm["enum"])
	if len(enum) == 0 {
		return true
	}
	fieldEnum := asList(fs["enum"])
	holds := func(v any) bool {
		text := fmt.Sprint(v)
		if len(fieldEnum) > 0 {
			return slices.ContainsFunc(fieldEnum, func(f any) bool { return fmt.Sprint(f) == text })
		}
		var err error
		switch schemaType(fs) {
		case "integer":
			_, err = strconv.ParseInt(text, 10, 64)
		case "number":
			_, err = strconv.ParseFloat(text, 64)
		case "boolean":
			_, err = strconv.ParseBool(text)
		}
		return err == nil
	}
	if !slices.ContainsFunc(enum, holds) {
		return false
	}
	direction := !slices.ContainsFunc(enum, func(v any) bool {
		return !slices.Contains(directionWords, strings.ToLower(str(v)))
	})
	return !direction || len(fieldEnum) > 0
}

// reads returns the query parameters that a list reads: those that page, filter and sort it.
func (p *opPlan) reads() map[string]bool {
	out := map[string]bool{}
	if p.page != nil {
		for _, n := range []string{p.page.size, p.page.offset, p.page.page, p.page.after, p.page.before, p.page.token} {
			if n != "" {
				out[n] = true
			}
		}
	}
	for _, f := range p.filters {
		out[f.name] = true
	}
	if p.sort != nil {
		out[p.sort.param] = true
	}
	return out
}

// lookupPlan finds one of m's records by the path's last parameter. It returns nil if that
// parameter names no field of m. x-liar-key, on the path or the model's schema, names the
// field outright.
func (a *analyzer) lookupPlan(m *model, item map[string]any, params []map[string]any, pattern string) *opPlan {
	last, segment := lastParam(pattern)
	if last == "" {
		return nil
	}
	if forced := a.forcedKey(item, m); forced != "" {
		return &opPlan{model: m, field: forced, param: last}
	}
	for _, name := range lookupNames(params, last) {
		if field := keyField(m.props, name, m.name); field != "" {
			return &opPlan{model: m, field: field, param: last}
		}
		// The record itself, as in /charges/{charge}, is its id. This holds on an item path only.
		onItem := strings.HasSuffix(pattern, "/{"+last+"}")
		if onItem && m.props["id"] != nil && namesTheModel(name, m.name, segment, singular(segment)) && !strings.HasPrefix(segment, "{") {
			return &opPlan{model: m, field: "id", param: last}
		}
		// The collection's own name works as the model's name does, as {animalId} under /animals.
		// This holds on an item path only: /owners/{ownerId}/pet answers a Pet, and ownerId is
		// not its id.
		if segment == "" || strings.HasPrefix(segment, "{") || !strings.HasSuffix(pattern, "/{"+last+"}") {
			continue
		}
		for _, prefix := range []string{segment, singular(segment)} {
			if field := prefixField(m.props, name, prefix); field != "" {
				return &opPlan{model: m, field: field, param: last}
			}
		}
	}
	return nil
}

// lastParam returns pattern's last path parameter, which is the record's own. Any parameter
// before it names a parent. segment is the literal segment just before it, the collection's
// name.
func lastParam(pattern string) (last, segment string) {
	var prev string
	for seg := range strings.SplitSeq(pattern, "/") {
		if strings.HasPrefix(seg, "{") {
			last, segment = strings.Trim(seg, "{}"), prev
		}
		prev = seg
	}
	return last, segment
}

// lookupNames returns the names that the path parameter last goes by. First comes the name
// that params declares for it, if it does. Then comes the name that liar's router gives it,
// because a path parameter that the spec does not declare among the parameters still names
// itself.
func lookupNames(params []map[string]any, last string) []string {
	for _, prm := range params {
		if str(prm["in"]) == "path" && paramName(str(prm["name"])) == last {
			return []string{str(prm["name"]), last}
		}
	}
	return []string{last}
}

// forcedKey returns the field that x-liar-key names on an item path or on m's schema, if m
// has that field.
func (a *analyzer) forcedKey(item map[string]any, m *model) string {
	for _, k := range []string{str(item["x-liar-key"]), str(obj(a.resolved(m.schema))["x-liar-key"])} {
		if k != "" && m.props[k] != nil {
			return k
		}
	}
	return ""
}

// singular returns the singular of a plural path segment, read the plain English way: pets
// is pet, categories is category. It is a second guess after the model's own name, never
// the first.
func singular(s string) string {
	switch {
	case strings.HasSuffix(s, "ies") && len(s) > 3:
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss"):
		return s[:len(s)-1]
	}
	return s
}

// keyField returns the field of a record that a path parameter names. That is the field of
// the same name, or the field left when the model's name is taken off the front of the
// parameter (petId on a Pet is id). Nothing else is guessed. /owners/{ownerId}/pet answers a
// Pet, but ownerId is not the pet's id, and a GET with no lookup still answers its model's
// value.
func keyField(props map[string]any, param, modelName string) string {
	if props[param] != nil {
		return param
	}
	return prefixField(props, param, modelName)
}

// separators holds what prefixField ignores in a name. It is built once, because a Replacer
// is built on its first use and prefixField runs once for each pair of field and model.
var separators = strings.NewReplacer("-", "", "_", "", ".", "", "$", "")

// prefixField returns the field that name names once the model's name is taken off its
// front, ignoring case, '-', '_', '.' and '$' in either. So petId, pet_id and PetID on a Pet
// are its id, and inbound_ach_transfer_id on an inbound_ach_transfer is its id. It returns ""
// if there is none.
func prefixField(props map[string]any, name, modelName string) string {
	normProps := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if _, taken := normProps[normName(k)]; !taken {
			normProps[normName(k)] = k
		}
	}
	norm := normName(name)
	if rest := strings.TrimPrefix(norm, normName(modelName)); rest != norm && normProps[rest] != "" {
		return normProps[rest]
	}
	return ""
}

// namesTheModel reports whether an item path's parameter names the record itself and not a
// field of it. A parameter does so if it is the model's or the collection's name, or the
// last words of one. An id after it makes no difference ({charge} for a charge,
// {transaction} for a customer_balance_transaction, {key_id} for a deploy_key). Such a
// parameter is the record's id.
func namesTheModel(param string, names ...string) bool {
	p := strings.TrimSuffix(normName(param), "id")
	if p == "" {
		return false
	}
	for _, n := range names {
		if n != "" && strings.HasSuffix(normName(n), p) {
			return true
		}
	}
	return false
}

// parameters returns an operation's own parameters and its path's, with the operation's
// winning on a name.
func (a *analyzer) parameters(item, op map[string]any) ([]map[string]any, error) {
	var out []map[string]any
	seen := map[string]bool{}
	for _, list := range [][]any{asList(op["parameters"]), asList(item["parameters"])} {
		for _, raw := range list {
			prm, err := a.spec.deref(raw)
			if err != nil {
				return nil, fmt.Errorf("parameters: %w", err)
			}
			if prm == nil {
				continue
			}
			k := str(prm["in"]) + " " + str(prm["name"])
			if !seen[k] {
				seen[k] = true
				out = append(out, prm)
			}
		}
	}
	return out, nil
}

// keyValue returns a key for a seed record whose key field has no example: 1, or, for a
// string key, the model's name and 1 (user1).
func keyValue(s any, modelName string) any {
	switch schemaType(obj(s)) {
	case "integer", "number":
		return 1.0
	}
	if obj(s)["format"] == "uuid" {
		return "00000000-0000-4000-8000-000000000001"
	}
	return strings.ToLower(modelName) + "1"
}

// dedupe keeps the first record of each key, or of each value when no field is a key. Two
// operations' examples are often the same record.
func dedupe(recs []any, keys []string) []any {
	seen := map[string]bool{}
	var out []any
	for _, r := range recs {
		var id []byte
		if len(keys) > 0 {
			parts := make([]any, len(keys))
			for i, k := range keys {
				parts[i] = obj(r)[k]
			}
			id, _ = json.Marshal(parts)
		} else {
			id, _ = json.Marshal(r)
		}
		if !seen[string(id)] {
			seen[string(id)] = true
			out = append(out, r)
		}
	}
	return out
}
