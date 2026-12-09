package openapi

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// A resource is stateful when the spec's structure gives complete evidence of one. The rule
// reads the spec's paths and shapes, and never what anything is called. The evidence is:
//
//   - a family of paths: a collection path and an item path one parameter below it, such as
//     /pets and /pets/{petId}, or /owners/{ownerId}/pets and /owners/{ownerId}/pets/{petId};
//   - a GET of the item path that answers one record of a model, bare or wrapped, keyed by the
//     field its parameter names;
//   - a GET somewhere that answers a list of the model, bare or wrapped;
//   - for a nested family, a field of the model for each parent parameter;
//   - an operation on the collection or the item path that writes the model.
//
// A singleton is a path with no parameter whose GET answers one record and whose PUT or
// PATCH writes it. With less evidence, the family or the operation stays as stateless as the
// spec alone makes it. The whole chain is required because a wrong reading of the spec's
// shapes turns a request that answered into one that fails, and a stateful import may never
// answer worse than the stateless one. A reading from names alone (a path called /users, a
// field called id) was rejected for the same reason: a spec spells its structure in names only
// in its path parameters and a few known fields.

// storePlan describes a stateful resource: a collection of the store, the model its records
// follow, and the field that keys them.
type storePlan struct {
	name      string // the store collection: the model's name, or the name x-liar-resource gives it
	model     *model
	key       string // "" for a singleton
	keyType   string // the type of key a create mints: integer, number, uuid or string
	singleton string // a singleton's pattern, which is also the key of its one record
	families  []*familyPlan
	stamps    []stamp        // readOnly date and date-time fields that a create sets from the clock
	defaults  map[string]any // declared defaults that a create fills in where the body leaves them out
	mark      string         // the mark written above its data/ file in the router's store::
}

// stamp is a readOnly date-time (or date) field that the server sets when it creates a
// record.
type stamp struct {
	field string
	date  bool // true for format date, which gets the clock's day and not its instant
}

// familyPlan is one collection path and the item path below it. A stateful resource is served
// at these paths.
type familyPlan struct {
	store      *storePlan
	collection string // pattern
	item       string // pattern
	param      string // the item path's parameter
	parents    []parentKey
}

// parentKey pairs a parameter of a nested collection path with the field of a record that
// holds it. A create sets the field from the path. A list and a lookup match on it.
type parentKey struct {
	param string // as the router names it
	field string
	typ   string // the type that the parameter's string is read as: integer, number, boolean or string
}

type writeKind int

const (
	writeCreate  writeKind = iota // POST to the collection: a new record
	writeReplace                  // PUT to the item, or to the collection with the key in the body
	writeUpsert                   // PUT to an item that declares 201: it creates the key it names
	writeMerge                    // PATCH, or POST to the item, read as an RFC 7396 merge patch
	writePatch                    // PATCH as application/json-patch+json, RFC 6902
	writeRemove                   // DELETE of the item
)

func (k writeKind) String() string {
	return [...]string{"creates", "replaces", "replaces, or creates the record its key names", "merges", "applies a JSON Patch", "removes"}[k]
}

// writePlan describes how one operation writes its resource's records.
type writePlan struct {
	store  *storePlan
	family *familyPlan // nil for a singleton
	kind   writeKind
	byBody bool     // a replace or merge at the collection path, where the body's key names the record
	wrap   []string // the path to the record inside the request body: [data] for { data: {...} }
	ignore []string // the readOnly fields, which a client does not set
	unset  []string // fields that a null in the body leaves out (see reqRecord.unset)
	// merge is set on a PATCH that takes a merge patch as well as a JSON Patch. The request's
	// Content-Type tells the two apart.
	merge bool
	// keyFromBody is set on a create whose body may name the key of its record. A create whose
	// body names no key, or whose key is readOnly, is given one.
	keyFromBody bool
	// The statuses that the write answers by itself, before refuse and its default. Each is ""
	// if the write answers none. missing is a request that names a record that is not stored.
	// conflict is a create that names a key that exists, which without it replaces that record.
	// created and updated are an upsert that creates or replaces. invalid is a JSON Patch that
	// does not apply.
	missing, conflict, created, updated, invalid string
	// keep lists the fields that a replace, a merge or a patch keeps from the record it changes.
	// They are its key, the fields the server sets, and the parents a nested record sits under.
	keep []string
	// fills are what a create puts in the fields that its body may leave out below the top level
	// of the record. new() merges only the top level, so a nested record would be stored as sent
	// and read back without a field that the record requires. computed are the top-level fields
	// that new() fills from the spec's example or a draw, because the body does not send them
	// and the create does not set them. The report names both as fields the mock does not
	// compute, except the pinned ones.
	fills    []fill
	computed []fill
}

// fill is a field of a record that a request body may leave out, and the value that a create
// puts there when it does.
type fill struct {
	at    []any  // the object that lacks the field: field names from the record, and nil for each item of a list
	field string // as the spec spells it
	from  string // const, default, example or drawn
	v     value  // the value, drawn from the seed that the create derives for the field
	// pinned is set for a field whose schema admits one value, a const or an enum of one. The
	// value is stored, but it holds no logic for the author, so the report does not name it.
	pinned bool
}

// String returns the field's path as the report names it: lines[].unit_price_cents.
func (f fill) String() string {
	var b strings.Builder
	for _, step := range f.at {
		if name, ok := step.(string); ok {
			if b.Len() > 0 {
				b.WriteString(".")
			}
			b.WriteString(name)
		} else {
			b.WriteString("[]")
		}
	}
	if b.Len() > 0 {
		b.WriteString(".")
	}
	return b.String() + f.field
}

// gap is a field that the record requires below its top level and that a request body need
// not send.
type gap struct {
	at     []any // as fill.at
	field  string
	schema any // the record's schema for the field
}

// planResources builds the resource graph. It decides which families of paths and which
// singletons are stateful resources, and what each operation on them does. It runs after
// the GETs that answer from records are planned.
func (a *analyzer) planResources(entries []pathEntry) {
	byPattern := map[string]pathEntry{}
	for _, e := range entries {
		if e.why != "" {
			continue
		}
		if _, ok := byPattern[e.pattern]; !ok {
			byPattern[e.pattern] = e
		}
	}
	lists := map[string]bool{}
	for _, plan := range a.records.plans {
		if plan.list {
			lists[plan.model.name] = true
		}
	}
	for _, item := range slices.Sorted(maps.Keys(byPattern)) {
		i := strings.LastIndex(item, "/")
		last := item[i+1:]
		if !strings.HasPrefix(last, "{") {
			continue
		}
		collection := item[:i]
		if collection == "" {
			collection = "/"
		}
		a.planFamily(byPattern, collection, item, strings.Trim(last, "{}"), lists)
	}
	for _, pattern := range slices.Sorted(maps.Keys(byPattern)) {
		if !strings.Contains(pattern, "{") {
			a.planSingleton(byPattern[pattern])
		}
	}
	a.explainStateless(entries)
}

// planFamily decides whether one pair of collection and item paths is a stateful resource.
// If it is not, planFamily records why.
func (a *analyzer) planFamily(byPattern map[string]pathEntry, collection, item, param string, lists map[string]bool) {
	ei := byPattern[item]
	ec, hasCollection := byPattern[collection]
	paths := []string{ei.path}
	if hasCollection {
		paths = []string{ec.path, ei.path}
	}
	miss := func(m *model, why string) {
		a.stateful.misses = append(a.stateful.misses, Miss{Paths: paths, Model: modelName(m), Why: why})
		for _, p := range []string{collection, item} {
			if _, ok := a.stateful.familyWhy[p]; !ok {
				a.stateful.familyWhy[p] = "the resource at " + strings.Join(paths, " and ") + " is not stateful: " + why
			}
		}
	}
	if ei.item["x-liar-resource"] == false || hasCollection && ec.item["x-liar-resource"] == false {
		miss(nil, "x-liar-resource is false")
		return
	}
	plan, m, why := a.readBack(ei, param)
	if plan == nil {
		miss(m, why)
		return
	}
	forced := a.forcedName(m, ei, ec)
	switch {
	case obj(a.resolved(m.schema))["x-liar-resource"] == false:
		miss(m, "x-liar-resource is false on "+m.name)
		return
	case !lists[m.name] && forced == "":
		miss(m, "no GET answers a list of "+m.name)
		return
	case len(a.records.keys[m.name]) != 1:
		miss(m, "its records are looked up by more than one field ("+strings.Join(a.records.keys[m.name], ", ")+")")
		return
	}
	parents, unheld := a.parentKeys(m, collection, plan.field)
	if unheld != "" {
		miss(m, "no field of "+m.name+" holds {"+unheld+"}, the parent a record belongs to")
		return
	}
	sp := a.stateful.stores[m.name]
	if sp == nil {
		sp = a.newStore(m, plan.field, forced)
	} else if sp.key != plan.field {
		miss(m, m.name+" is already stateful, keyed by "+sp.key)
		return
	}
	fam := &familyPlan{store: sp, collection: collection, item: item, param: param, parents: parents}
	writes, opWhy := a.familyWrites(byPattern, fam)
	if len(writes) == 0 {
		miss(m, "nothing on "+strings.Join(paths, " or ")+" writes a "+m.name)
		return
	}
	if a.stateful.stores[m.name] == nil {
		a.stateful.stores[m.name] = sp
	}
	sp.families = append(sp.families, fam)
	a.stateful.families[collection] = append(a.stateful.families[collection], fam)
	a.stateful.families[item] = append(a.stateful.families[item], fam)
	maps.Copy(a.stateful.writes, writes)
	maps.Copy(a.stateful.opWhy, opWhy)
}

// readBack returns the plan by which the item path's GET reads one record back by param, and
// the model of that record. Without such a plan, it returns the reason, and the model the
// GET answers if it answers one.
func (a *analyzer) readBack(ei pathEntry, param string) (*opPlan, *model, string) {
	get := obj(ei.item["get"])
	if get == nil {
		return nil, nil, "no GET of " + ei.path + " reads one record back"
	}
	if plan := a.records.plans["get "+ei.path]; plan != nil && !plan.list && plan.param == param {
		return plan, plan.model, ""
	}
	if m := a.itemModel(get); m != nil {
		return nil, m, "{" + param + "} names no field of " + m.name + "; x-liar-key on the path names the one it is"
	}
	return nil, nil, "GET " + ei.path + " answers no record of a component schema"
}

// parentKeys returns the field of m that holds each parent parameter in collection, such as
// ownerId for /owners/{ownerId}/pets. key is m's own key field, which holds no parent.
// unheld is a parent that no field holds.
func (a *analyzer) parentKeys(m *model, collection, key string) (parents []parentKey, unheld string) {
	for seg := range strings.SplitSeq(collection, "/") {
		if !strings.HasPrefix(seg, "{") {
			continue
		}
		p := strings.Trim(seg, "{}")
		field := parentField(m.props, p)
		// A parent named {id} is not the record's own id. The key holds the record, not its
		// parent.
		if field == "" || field == key {
			return nil, p
		}
		parents = append(parents, parentKey{param: p, field: field, typ: scalarType(obj(a.resolved(m.props[field])))})
	}
	return parents, ""
}

// familyWrites returns what each write on fam's paths does, keyed by "<METHOD> <pattern>".
// It also returns why each of the other operations writes nothing.
func (a *analyzer) familyWrites(byPattern map[string]pathEntry, fam *familyPlan) (writes map[string]*writePlan, why map[string]string) {
	writes = map[string]*writePlan{}
	why = map[string]string{}
	for _, pattern := range []string{fam.collection, fam.item} {
		e, ok := byPattern[pattern]
		if !ok {
			continue
		}
		for _, method := range []string{"post", "put", "patch", "delete"} {
			op := obj(e.item[method])
			if op == nil {
				continue
			}
			k := strings.ToUpper(method) + " " + pattern
			if w, reason := a.writeOf(fam.store, fam, pattern == fam.item, method, op); w != nil {
				writes[k] = w
			} else {
				why[k] = reason
			}
		}
	}
	return writes, why
}

// newStore returns the stateful resource that m becomes, keyed by key, with the fields that
// a create sets itself.
func (a *analyzer) newStore(m *model, key, name string) *storePlan {
	sp := &storePlan{name: cmp.Or(name, m.name), model: m, key: key, defaults: map[string]any{}}
	if key != "" {
		ks := obj(a.resolved(m.props[key]))
		switch t := schemaType(ks); {
		case t == "integer" || t == "number":
			sp.keyType = t
		case ks["format"] == "uuid":
			sp.keyType = "uuid"
		default:
			sp.keyType = "string"
		}
	}
	for _, f := range slices.Sorted(maps.Keys(m.props)) {
		fs := obj(a.resolved(m.props[f]))
		if f == key {
			continue
		}
		if slices.Contains(m.readOnly, f) && schemaType(fs) == "string" && (fs["format"] == "date-time" || fs["format"] == "date") {
			sp.stamps = append(sp.stamps, stamp{field: f, date: fs["format"] == "date"})
			continue
		}
		if d, ok := fs["default"]; ok && !slices.Contains(m.writeOnly, f) && defaultFits(fs, d) {
			sp.defaults[f] = d
		}
	}
	return sp
}

// defaultFits reports whether a declared default is a value of the field's own type. A create
// that fills it in then stores what the schema admits. A spec may declare default: null on a
// field that is not nullable.
func defaultFits(fs map[string]any, d any) bool {
	if d == nil {
		return nullable(fs)
	}
	switch schemaType(fs) {
	case "string":
		_, ok := d.(string)
		return ok
	case "integer", "number":
		_, ok := d.(float64)
		return ok
	case "boolean":
		_, ok := d.(bool)
		return ok
	case "array":
		_, ok := d.([]any)
		return ok
	case "object":
		_, ok := d.(map[string]any)
		return ok
	}
	return true
}

func modelName(m *model) string {
	if m == nil {
		return ""
	}
	return m.name
}

// forcedName returns the name that x-liar-resource gives m's collection, on its paths or its
// schema, or "" if there is none.
func (a *analyzer) forcedName(m *model, entries ...pathEntry) string {
	for _, e := range entries {
		if s := str(e.item["x-liar-resource"]); s != "" {
			return s
		}
	}
	return str(obj(a.resolved(m.schema))["x-liar-resource"])
}

// itemModel returns the model that a GET answers one record of, bare or wrapped, or nil.
func (a *analyzer) itemModel(op map[string]any) *model {
	rs, err := a.declaredResponses(op)
	if err != nil {
		return nil
	}
	for _, r := range rs.list {
		if r.key == rs.dflt {
			_, media, isJSON := pickMedia(obj(r.resp["content"]))
			if !isJSON {
				return nil
			}
			// If the wrapper is a model of its own, it names the record inside it, if any.
			if m, _ := a.wrappedRecord(media["schema"]); m != nil {
				return m
			}
			m, _ := a.recordIn(media["schema"])
			return m
		}
	}
	return nil
}

// parentField returns the field of a record that holds a parent's parameter: the field of
// that name, compared ignoring case, '-' and '_', so {owner_id} matches ownerId.
func parentField(props map[string]any, param string) string {
	if props[param] != nil {
		return param
	}
	want := normName(param)
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if normName(k) == want {
			return k
		}
	}
	return ""
}

// writeOf returns what an operation on one of a family's paths writes, or why it writes
// nothing.
func (a *analyzer) writeOf(sp *storePlan, fam *familyPlan, onItem bool, method string, op map[string]any) (*writePlan, string) {
	m := sp.model
	rs, _ := a.declaredResponses(op)
	if method == "delete" {
		if !onItem {
			return nil, "a DELETE of the whole collection"
		}
		w := &writePlan{store: sp, family: fam, kind: writeRemove}
		w.settle(rs)
		return w, ""
	}
	body, why := a.requestRecord(op, m, sp.key, method == "post" && !onItem)
	w := &writePlan{store: sp, family: fam}
	if body != nil {
		w.wrap, w.ignore, w.unset = body.wrap, body.ignore, body.unset
	}
	switch {
	case method == "patch" && onItem && body != nil && body.jsonPatch:
		w.kind, w.merge = writePatch, body.record
		w.settle(rs)
		return w, ""
	case body == nil || !body.record:
		if method == "post" && onItem {
			return nil, "a POST to one " + m.name + " that sends no " + m.name + ": an action, whose effect the spec does not say"
		}
		return nil, why
	case method == "post" && onItem:
		w.kind = writeMerge
	case method == "post":
		w.kind = writeCreate
		w.fills = a.fillsFor(body.gaps)
		w.computed = a.computedFor(sp, fam, body)
	case method == "put" && onItem && rs.has["201"]:
		w.kind = writeUpsert
	case method == "put":
		w.kind = writeReplace
	default:
		w.kind = writeMerge
	}
	if !onItem && method != "post" {
		switch {
		case len(fam.parents) > 0:
			return nil, "a write to a nested collection that is not a create"
		case slices.Contains(m.readOnly, sp.key):
			return nil, "its body cannot name the record, since " + sp.key + " is readOnly"
		case !body.hasKey:
			return nil, "its body has no " + sp.key + " to name the record by"
		}
		w.byBody = true
	}
	w.settle(rs)
	return w, ""
}

// settle decides what w answers by itself, from rs (the responses its operation declares),
// and what w keeps of the record it changes.
func (w *writePlan) settle(rs opResponses) {
	sp := w.store
	switch w.kind {
	case writeCreate:
		w.keyFromBody = !slices.Contains(sp.model.readOnly, sp.key)
		if w.keyFromBody && rs.has["409"] {
			w.conflict = "409"
		}
	case writeUpsert:
		// It answers its default status when it replaces, unless that default is the 201 it creates
		// with.
		w.created, w.updated = "201", rs.dflt
		if rs.dflt == "201" {
			w.updated = rs.firstOther("201")
		}
		// This path must not replace or create a record that sits under other parents.
		if len(w.family.parents) > 0 {
			w.missing = "404"
		}
	default:
		w.missing = "404"
	}
	if w.kind == writePatch {
		w.invalid = patchInvalid(rs.has)
	}
	keep := map[string]bool{}
	if sp.key != "" {
		keep[sp.key] = true
	}
	for _, f := range sp.model.readOnly {
		keep[f] = true
	}
	if w.family != nil {
		for _, p := range w.family.parents {
			keep[p.field] = true
		}
	}
	w.keep = slices.Sorted(maps.Keys(keep))
}

// bodyFields returns the fields of the request body that w stores.
func (w *writePlan) bodyFields() fieldsValue {
	return fieldsValue{ignore: w.ignore, at: w.wrap, unset: w.unset}
}

// answered returns the statuses that w answers by itself.
func (w *writePlan) answered() []string {
	var out []string
	for _, s := range []string{w.missing, w.conflict, w.created, w.updated, w.invalid} {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// fillsFor returns the values that a create puts where its body leaves out a field that the
// record requires.
func (a *analyzer) fillsFor(gaps []gap) []fill {
	var out []fill
	for _, g := range gaps {
		d := drawer{a: a, defaultFirst: true}
		v, ok := d.value(g.schema, seed{root: "seed"}, g.field, 0)
		if !ok {
			v = nullValue
		}
		out = append(out, fill{at: g.at, field: g.field, from: a.fillSource(g.schema), v: v, pinned: a.pinned(g.schema)})
	}
	return out
}

// fillSource returns where a fill's value comes from: the schema's const, its declared
// default, its example, or a draw. That model's new() draws a reference to a component
// schema.
func (a *analyzer) fillSource(s any) string {
	if a.modelOf(s) != nil {
		return "drawn"
	}
	sm := obj(a.resolved(s))
	switch {
	case has(sm, "const"):
		return "const"
	case has(sm, "default") && defaultFits(sm, sm["default"]):
		return "default"
	case has(sm, "example"), len(asList(sm["examples"])) > 0:
		return "example"
	}
	return "drawn"
}

func has(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

// computedFor returns the top-level fields of a create's record that nothing sets. Neither
// the body nor the create sets them (the create sets the key, a clock stamp, a declared
// default and a parent from the path). So the model's new() fills them from the spec's
// example or a draw on every answer. The mock does not compute them, and the report says
// which.
func (a *analyzer) computedFor(sp *storePlan, fam *familyPlan, body *reqRecord) []fill {
	set := map[string]bool{sp.key: true}
	for _, st := range sp.stamps {
		set[st.field] = true
	}
	for f := range sp.defaults {
		set[f] = true
	}
	if fam != nil {
		for _, p := range fam.parents {
			set[p.field] = true
		}
	}
	for _, f := range body.sent {
		set[f] = true
	}
	// An optional field that nobody sends is drawn too. A record is not expected to hold it, so
	// the report names only what the schema requires.
	var out []fill
	for _, f := range slices.Sorted(slices.Values(a.requiredOf(sp.model.schema))) {
		fs, declared := sp.model.props[f]
		if !declared || set[f] || slices.Contains(sp.model.writeOnly, f) || a.pinned(fs) || slices.ContainsFunc(out, func(o fill) bool { return o.field == f }) {
			continue
		}
		out = append(out, fill{field: f})
	}
	return out
}

// pinned reports whether a schema admits one value, a const or an enum of one. Nobody needs
// to write logic for such a field, such as Stripe's object: "charge".
func (a *analyzer) pinned(s any) bool {
	sm := obj(a.resolved(s))
	return has(sm, "const") || len(asList(sm["enum"])) == 1
}

// patchInvalid returns the declared status that answers a JSON Patch that does not apply. It
// prefers the 422 or 409 of RFC 5789, then the operation's 400, and else 422 even if the
// operation does not declare it.
func patchInvalid(declared map[string]bool) string {
	for _, k := range []string{"422", "409", "400"} {
		if declared[k] {
			return k
		}
	}
	return "422"
}

// reqRecord describes what a request body says of a record.
type reqRecord struct {
	record bool     // the body holds a record of the model, or the part of one that a client sets
	wrap   []string // the path to the record inside the body
	ignore []string // the readOnly fields of the body and of the model
	hasKey bool     // the body's schema declares the key field
	// unset lists fields that the body may send as null and that the record cannot hold null
	// in. A null sent for one leaves the field out, as a merge patch reads null.
	unset     []string
	jsonPatch bool // the body may be sent as application/json-patch+json
	// gaps are the fields that the record requires below its top level and that the body may
	// leave out (a create's only). sent are the top-level fields that the body sets: its own
	// fields, except the readOnly ones.
	gaps []gap
	sent []string
}

// requestRecord reads an operation's request body for a record of m. The body holds a record
// if its schema is the model itself, or a schema whose fields are all m's with types that
// agree. The second case is a separate create or update schema, joined to the model by its
// fields and not its name. Either may be bare or the one field of a wrapper object
// ({ data: {...} }). why says why the body holds none.
func (a *analyzer) requestRecord(op map[string]any, m *model, key string, create bool) (*reqRecord, string) {
	rb, err := a.spec.deref(op["requestBody"])
	if err != nil || rb == nil {
		return nil, "it sends no request body"
	}
	schema, isJSON, jsonPatch := bodySchema(obj(rb["content"]))
	if !isJSON {
		if jsonPatch {
			return &reqRecord{jsonPatch: true}, ""
		}
		return nil, "its request body is not JSON"
	}
	record, wrap, gaps, ok := a.bodyRecord(schema, m, create)
	if !ok {
		if jsonPatch {
			return &reqRecord{jsonPatch: true}, ""
		}
		return nil, "its request body is not a " + m.name + ", nor the fields of one"
	}
	props := a.properties(record)
	if a.modelOf(record) == m {
		props = m.props
	}
	ignore := map[string]bool{}
	for _, f := range m.readOnly {
		ignore[f] = true
	}
	for _, f := range a.markedFields(props, "readOnly") {
		ignore[f] = true
	}
	out := &reqRecord{record: true, wrap: wrap, jsonPatch: jsonPatch, gaps: gaps}
	out.ignore = slices.Sorted(maps.Keys(ignore))
	for _, f := range slices.Sorted(maps.Keys(props)) {
		if nullable(obj(a.resolved(props[f]))) && m.props[f] != nil && !nullable(obj(a.resolved(m.props[f]))) {
			out.unset = append(out.unset, f)
		}
	}
	_, out.hasKey = props[key]
	slices.SortFunc(out.gaps, func(x, y gap) int {
		return strings.Compare(fill{at: x.at, field: x.field}.String(), fill{at: y.at, field: y.field}.String())
	})
	for f := range props {
		if !ignore[f] {
			out.sent = append(out.sent, f)
		}
	}
	slices.Sort(out.sent)
	return out, ""
}

// bodySchema returns the schema of a request body's JSON content. That is application/json's
// schema, as pickMedia picks it, else the schema of the first JSON or */* media type. isJSON
// reports whether there is one, and jsonPatch whether the body may be sent as a JSON Patch
// instead.
func bodySchema(content map[string]any) (schema any, isJSON, jsonPatch bool) {
	for _, mt := range slices.Sorted(maps.Keys(content)) {
		if isPatchMedia(mt) {
			jsonPatch = true
			continue
		}
		if !isJSON && (isJSONMedia(mt) || mt == "*/*") {
			schema, isJSON = obj(content[mt])["schema"], true
		}
	}
	// Prefer application/json, as pickMedia does, when there is one.
	if mt, media, picked := pickMedia(content); picked && !strings.Contains(strings.ToLower(mt), "json-patch") {
		schema = media["schema"]
	}
	return schema, isJSON, jsonPatch
}

// bodyRecord finds a record of m in a request body's schema: the schema itself, or the one
// field of a wrapper object, at wrap. It returns the record's schema. For a create, it also
// returns the fields that the record requires below its top level and that the body may
// leave out.
func (a *analyzer) bodyRecord(schema any, m *model, create bool) (record any, wrap []string, gaps []gap, ok bool) {
	// Only a create fills in what its body leaves out below the top level. A replace, a merge
	// or an upsert stores the nested record as sent. So a body that lacks a required field of
	// it is not the record.
	var collect *[]gap
	if create {
		collect = &gaps
	}
	if a.fieldsOfModel(schema, m, collect) {
		return schema, nil, gaps, true
	}
	props := a.properties(schema)
	if len(props) != 1 {
		return nil, nil, nil, false
	}
	for name, inner := range props {
		// The failed match above may have noted gaps. They do not belong to this record.
		gaps = nil
		if a.fieldsOfModel(inner, m, collect) {
			return inner, []string{name}, gaps, true
		}
	}
	return nil, nil, nil, false
}

// fieldsOfModel reports whether a schema is m, or an object whose fields are all m's. Each
// field must hold what m's field holds, as far as the two schemas say (see agrees). gaps is
// nil when a field that the record requires below its top level must be sent. Otherwise such
// a field is appended to gaps, for the create that stores the record to fill in.
func (a *analyzer) fieldsOfModel(s any, m *model, gaps *[]gap) bool {
	if a.modelOf(s) == m {
		return true
	}
	if !a.isObjectish(s) || a.modelOf(s) != nil && a.modelOf(s).mapOnly {
		return false
	}
	props := a.properties(s)
	if len(props) == 0 {
		return false
	}
	for k, ps := range props {
		mp, ok := m.props[k]
		if !ok || !a.agrees(ps, mp, 0, gaps, []any{k}) {
			return false
		}
	}
	return true
}

// agrees reports whether a value that a request sends as schema sent is one that a record
// holds as schema held, as far as the schemas say. The schemas agree if they are one model,
// or the same kind of value. Lists agree if their items agree. Objects agree if their fields
// are the record's and leave out no field that the record's schema requires. A field one
// level down replaces the record's whole field, and the model's new() fills in only the top
// level. So a field that it leaves out and that the record requires would be missing from a
// response, and that is a mismatch. The exception is when gaps is not nil. Then the field is
// appended to gaps, at the place that at names, for a create to fill in. A schema that says
// no kind agrees with any.
func (a *analyzer) agrees(sent, held any, depth int, gaps *[]gap, at []any) bool {
	if depth > 4 {
		return true
	}
	if m := a.modelOf(sent); m != nil && m == a.modelOf(held) {
		return true
	}
	ks, kh := a.kind(sent), a.kind(held)
	switch {
	case ks == "" || kh == "":
		return true
	case ks != kh:
		return false
	case depth > 0 && nullable(obj(a.resolved(sent))) && !nullable(obj(a.resolved(held))):
		return false
	case ks == "array":
		return a.agrees(obj(a.resolved(sent))["items"], obj(a.resolved(held))["items"], depth+1, gaps, append(slices.Clip(at), nil))
	case ks != "object":
		return true
	}
	sp, hp := a.properties(sent), a.properties(held)
	if len(sp) == 0 || len(hp) == 0 {
		return true
	}
	for k, v := range sp {
		h, ok := hp[k]
		if !ok || !a.agrees(v, h, depth+1, gaps, append(slices.Clip(at), k)) {
			return false
		}
	}
	return a.leavesOutNoRequired(sent, held, hp, gaps, at)
}

// leavesOutNoRequired reports whether schema sent requires every field that the record's
// schema held requires and is not readOnly, where hp is held's fields. With gaps not nil, a
// field that sent leaves out and the record describes is appended to gaps, at the place that
// at names, and is not a mismatch.
func (a *analyzer) leavesOutNoRequired(sent, held any, hp map[string]any, gaps *[]gap, at []any) bool {
	required := a.requiredOf(sent)
	for _, r := range a.requiredOf(held) {
		if slices.Contains(required, r) || a.marked(hp[r], "readOnly") {
			continue
		}
		// A required field that the record does not describe has nothing to fill it from. A
		// writeOnly field is never shown, but a stored value would be shown.
		if gaps == nil || hp[r] == nil || a.marked(hp[r], "writeOnly") {
			return false
		}
		*gaps = append(*gaps, gap{at: at, field: r, schema: hp[r]})
	}
	return true
}

// kind returns what a schema's values are: its type (the first that is not null), or object
// for a schema that names fields or combines objects. It returns "" if the schema says none.
func (a *analyzer) kind(s any) string {
	sm := obj(a.resolved(s))
	for _, t := range asList(sm["type"]) {
		if t != "null" {
			return str(t)
		}
	}
	if t := str(sm["type"]); t != "" {
		return t
	}
	if a.isObjectish(s) {
		return "object"
	}
	if sm["items"] != nil {
		return "array"
	}
	return ""
}

// requiredOf returns the fields a schema requires, including those of allOf's branches.
func (a *analyzer) requiredOf(s any) []string {
	var out []string
	var walk func(any, int)
	walk = func(s any, depth int) {
		sm := obj(a.resolved(s))
		if sm == nil || depth > 16 {
			return
		}
		for _, sub := range asList(sm["allOf"]) {
			walk(sub, depth+1)
		}
		for _, r := range asList(sm["required"]) {
			out = append(out, str(r))
		}
	}
	walk(s, 0)
	return out
}

// planSingleton decides whether a path with no parameter is a singleton. A singleton has a
// GET that answers one record of a model that has no other records, and a PUT or PATCH that
// writes it.
func (a *analyzer) planSingleton(e pathEntry) {
	get := obj(e.item["get"])
	if get == nil || a.records.plans["get "+e.path] != nil {
		return
	}
	m := a.itemModel(get)
	if m == nil {
		return
	}
	var writers []string
	for _, method := range []string{"put", "patch"} {
		if obj(e.item[method]) != nil {
			writers = append(writers, method)
		}
	}
	if len(writers) == 0 {
		return
	}
	miss := func(why string) {
		a.stateful.misses = append(a.stateful.misses, Miss{Paths: []string{e.path}, Model: m.name, Why: why, Singleton: true})
		a.stateful.familyWhy[e.pattern] = e.path + " is not a stateful singleton: " + why
	}
	switch {
	case e.item["x-liar-resource"] == false || obj(a.resolved(m.schema))["x-liar-resource"] == false:
		miss("x-liar-resource is false")
		return
	case a.stateful.stores[m.name] != nil && a.stateful.stores[m.name].singleton == "":
		miss(m.name + " is a keyed resource, and " + e.path + " names none of its records")
		return
	case a.stateful.stores[m.name] == nil && a.records.byModel[m.name] != nil:
		miss(m.name + "'s records are looked up by key, and " + e.path + " names none of them")
		return
	case a.stateful.stores[m.name] != nil:
		miss(m.name + " is already the singleton at " + a.stateful.stores[m.name].singleton)
		return
	}
	sp := a.newStore(m, "", a.forcedName(m, e))
	sp.singleton = e.pattern
	writes := map[string]*writePlan{}
	for _, method := range writers {
		op := obj(e.item[method])
		body, why := a.requestRecord(op, m, "", false)
		k := strings.ToUpper(method) + " " + e.pattern
		w := &writePlan{store: sp, kind: writeReplace}
		switch {
		case method == "patch" && body != nil && body.jsonPatch:
			w.kind, w.merge = writePatch, body.record
		case body == nil || !body.record:
			a.stateful.opWhy[k] = why
			continue
		case method == "patch":
			w.kind = writeMerge
		}
		w.wrap, w.ignore, w.unset = body.wrap, body.ignore, body.unset
		rs, _ := a.declaredResponses(op)
		w.settle(rs)
		writes[k] = w
	}
	if len(writes) == 0 {
		miss("neither its PUT nor its PATCH sends a " + m.name)
		return
	}
	a.stateful.stores[m.name] = sp
	a.stateful.singletons[e.pattern] = sp
	a.records.byModel[m.name] = a.seedRecords(m, a.records.examples[m.name], nil)[:1]
	maps.Copy(a.stateful.writes, writes)
}

// explainStateless records, for every operation that no stateful resource covers, why it is
// stateless.
func (a *analyzer) explainStateless(entries []pathEntry) {
	items := a.itemPatterns()
	for _, e := range entries {
		if e.why != "" {
			continue
		}
		for _, method := range e.methods {
			if a.stateful.writes[sentAs(method)+" "+e.pattern] != nil || a.readRole(method, e) != "" {
				continue
			}
			a.stateful.stateless = append(a.stateful.stateless, StatelessOp{Op: sentAs(method) + " " + e.path, Why: a.statelessWhy(e, method, items)})
		}
	}
}

// itemPatterns returns the item paths of every family, longest first, so that an action
// belongs to the innermost record.
func (a *analyzer) itemPatterns() []string {
	var items []string
	for p, fams := range a.stateful.families {
		for _, f := range fams {
			if f.item == p {
				items = append(items, p)
			}
		}
	}
	slices.SortFunc(items, func(x, y string) int { return cmp.Or(cmp.Compare(len(y), len(x)), cmp.Compare(x, y)) })
	return items
}

// statelessWhy returns why method on e keeps nothing. It prefers the reason that the analysis
// gave for the operation or its family, and else what the operation's place among the
// resources' paths says. items is the result of itemPatterns.
func (a *analyzer) statelessWhy(e pathEntry, method string, items []string) string {
	if why := cmp.Or(a.stateful.opWhy[sentAs(method)+" "+e.pattern], a.stateful.familyWhy[e.pattern]); why != "" {
		return why
	}
	if method != "get" {
		for _, item := range items {
			if strings.HasPrefix(e.pattern, item+"/") {
				return "an action on one " + a.stateful.families[item][0].store.model.name + ", whose effect the spec does not say"
			}
		}
	}
	plan := a.records.plans["get "+e.path]
	if plan != nil && plan.list && !a.collections[e.pattern] && a.stateful.stores[plan.model.name] == nil {
		return "no item path below " + e.path + " reads one " + plan.model.name + " back by its key"
	}
	if method == "get" && plan != nil {
		return "it reads data/" + plan.model.stem + ".json, which no write changes: " + plan.model.name + " is not a stateful resource"
	}
	return "it is on no resource's paths"
}

// readRole returns what a GET does with a stateful resource's records: "lists" them, "reads"
// one, or "" if it reads none.
func (a *analyzer) readRole(method string, e pathEntry) string {
	if method != "get" {
		return ""
	}
	if sp := a.stateful.singletons[e.pattern]; sp != nil {
		return "reads"
	}
	plan := a.records.plans["get "+e.path]
	if plan == nil || a.stateful.stores[plan.model.name] == nil {
		return ""
	}
	if plan.list {
		return "lists"
	}
	return "reads"
}

// familyAt returns the family whose path pattern is pattern, as its collection (item false)
// or as its item (item true).
func (a *analyzer) familyAt(pattern string, item bool) *familyPlan {
	for _, f := range a.stateful.families[pattern] {
		if item && f.item == pattern || !item && f.collection == pattern {
			return f
		}
	}
	return nil
}
