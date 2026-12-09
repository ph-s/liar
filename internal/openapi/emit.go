package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// emit returns each Jsonnet file of the mock, keyed by path, written from p. It decides
// nothing. Every choice, down to which locals a file binds and what each mark says, is
// already in p.
func emit(p *Plan, opts Options) (map[string]string, error) {
	files := map[string]string{}
	for _, m := range p.models {
		files["model/"+m.stem+".libsonnet"] = emitModel(m)
	}
	for _, rf := range p.routes {
		files["routes/"+rf.name+".jsonnet"] = emitRoute(rf)
	}
	if len(p.data) > 0 {
		check, err := emitCheck(p)
		if err != nil {
			return nil, err
		}
		files["lib/check.libsonnet"] = check
	}
	if p.errModel != nil {
		files["lib/errors.jsonnet"] = emitErrors(p)
	}
	if len(p.bundled) > 0 || p.ignoring() {
		files["lib/schemas.libsonnet"] = emitSchemas(p)
	}
	files["liar.jsonnet"] = emitRouter(p, opts.Source, opts.From)
	if p.webhooks != nil {
		files["lib/webhooks.libsonnet"] = emitWebhooks(p.webhooks)
	}
	if p.authorize != nil {
		files["lib/authorize.libsonnet"] = emitAuthorize(p.authorize)
	}
	return files, nil
}

// ignoring reports whether p has a schema that leaves out the fields it marks. These are a
// request body's readOnly fields, or a data/ record's writeOnly fields. lib/schemas.libsonnet's
// ignoring does the leaving out.
func (p *Plan) ignoring() bool {
	for _, rf := range p.routes {
		if slices.ContainsFunc(rf.schemas, func(s bundle) bool { return s.ignoring != "" }) {
			return true
		}
	}
	return slices.ContainsFunc(p.data, func(d *recordSet) bool { return d.schema.ignoring != "" })
}

// modelLocals lists what a model file binds in the scope where a model's identifier is used:
// new()'s parameters.
var modelLocals = []string{"fields", "seed", "is"}

func emitModel(m *model) string {
	var def string
	switch {
	case m.alias == m:
		def = "new(fields={}, seed=0):: fields,"
	case m.alias != nil:
		def = fmt.Sprintf("new(fields={}, seed=0):: %s.new(fields, seed),", m.alias.ident)
	case len(m.choices) > 1 || len(m.choices) > 0 && m.fallback != nil:
		// Use the alternative that a record's own discriminator value names. Otherwise use
		// defaultMapping's, and otherwise the first.
		var b strings.Builder
		fmt.Fprintf(&b, "new(fields={}, seed=0)::\nlocal is = if std.isObject(fields) then std.get(fields, %s) else null;\n", literal(m.choose))
		named, otherwise := m.choices[1:], m.choices[0].v
		if m.fallback != nil {
			named, otherwise = m.choices, m.fallback
		}
		for i, c := range named {
			if i > 0 {
				b.WriteString("else ")
			}
			fmt.Fprintf(&b, "if is == %s then %s + fields\n", literal(c.is), expr(c.v))
		}
		fmt.Fprintf(&b, "else %s + fields,", expr(otherwise))
		def = b.String()
	case m.mapOnly:
		// A map's keys are data. A record names all of them, so the drawn entry is not merged in.
		def = fmt.Sprintf("new(fields={}, seed=0):: if fields == {} then %s else fields,", expr(m.value))
	case m.objectish && len(m.writeOnly) > 0:
		def = fmt.Sprintf("// %s: writeOnly, so a client sends it and no response or record shows it.\nnew(fields={}, seed=0):: %s,",
			commented(strings.Join(m.writeOnly, ", ")), removeFields(expr(m.value)+" + fields", m.writeOnly))
	case m.objectish:
		def = fmt.Sprintf("new(fields={}, seed=0):: %s + fields,", expr(m.value))
	default:
		def = fmt.Sprintf("new(fields=null, seed=0):: if fields == null then %s else fields,", expr(m.value))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// %s, as the spec's components/schemas describes it.\n//\n", commented(m.name))
	b.WriteString("// Each field is the spec's own example where it gives one, and a seeded rand.* value\n")
	b.WriteString("// where it does not. new(fields) merges fields over them, so a route or a fixture names\n")
	b.WriteString("// only what differs; seed draws another record. This file is where what a record looks\n")
	fmt.Fprintf(&b, "// like changes. Its JSON Schema, which a request body is checked against, is\n// ../schema/%s.json.\n", m.stem)
	if locals := emitLocals(m.uses, m, ""); locals != "" {
		b.WriteString("\n" + locals)
	}
	fmt.Fprintf(&b, "\n{\n%s\n}\n", def)
	return b.String()
}

// removeFields returns the Jsonnet for the object x without fields.
func removeFields(x string, fields []string) string {
	if len(fields) == 1 {
		return fmt.Sprintf("std.objectRemoveKey(%s, %s)", x, literal(fields[0]))
	}
	return fmt.Sprintf("std.foldl(std.objectRemoveKey, %s, %s)", literalLine(stringsAny(fields)), x)
}

// emitLocals binds what u names: every model except self, imported from prefix, and the
// rand natives.
func emitLocals(u uses, self *model, prefix string) string {
	var b strings.Builder
	var ms []*model
	for _, m := range u.models {
		if m != self {
			ms = append(ms, m)
		}
	}
	sortModelsByStem(ms)
	for _, m := range ms {
		fmt.Fprintf(&b, "local %s = import %s;\n", m.ident, literal(prefix+m.stem+".libsonnet"))
	}
	if *u.rand {
		if len(ms) > 0 {
			b.WriteString("\n")
		}
		b.WriteString("local rand = import 'liar/rand.libsonnet';\n")
	}
	return b.String()
}

// routeLocals lists what a route file binds in the scope where a model's identifier is used.
// They are the libraries, the request body schemas and records, a lookup's record, the route
// function's request, and a records comprehension's variable.
var routeLocals = []string{"http", "url", "uuid", "freshUuid", "responses", "response", "callbacks", "res", "named", "c", "body", "k", "v", "drawn", "base", "item", "i", "seed", "errors", "store", "time", "jsonpatch", "api", "schemaFiles", "schemas", "records", "found", "stored", "rec", "fields", "patched", "page", "req", "r", "rows", "matched", "param", "compute", "refuse", "proposed", "refused", "now"}

func emitRoute(rf *routeFile) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// The %s operations.\n//\n", commented(rf.name))
	b.WriteString("// Each builds the response it answers with, and declares what the spec does: every status\n")
	b.WriteString("// it can answer (responses), its parameters and its request body. http.answer gives the\n")
	b.WriteString("// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or\n")
	b.WriteString("// a body that breaks its schema, in place of the operation's own.\n\n")
	b.WriteString("local http = import 'liar/http.libsonnet';\n")
	if rf.errors {
		b.WriteString("local errors = import '../lib/errors.jsonnet';\n")
	}
	if rf.store {
		b.WriteString("local store = import 'liar/store.libsonnet';\n")
	}
	if rf.clock {
		b.WriteString("local time = import 'liar/time.libsonnet';\n")
	}
	if rf.patch {
		b.WriteString("local jsonpatch = import 'liar/jsonpatch.libsonnet';\n")
	}
	// What the operations call decides the imports. A list, a lookup in data/ and a filter each
	// call liar/api. This replaces keeping a flag for each call in step with the emitter.
	var ops strings.Builder
	for _, p := range rf.paths {
		fmt.Fprintf(&ops, "%s: {\n", literal(p))
		for _, o := range rf.ops[p] {
			ops.WriteString(emitOperation(o))
		}
		ops.WriteString("},\n")
	}
	b.WriteString(libraryImports(ops.String()))
	if slices.ContainsFunc(rf.schemas, func(s bundle) bool { return len(s.deps) > 0 || s.ignoring != "" }) {
		b.WriteString("local schemaFiles = import '../lib/schemas.libsonnet';\n")
	}
	b.WriteString(emitLocals(rf.uses, nil, "../model/"))
	if len(rf.schemas) > 0 {
		b.WriteString("\n// The request body schemas, each with the schemas it refers to.\nlocal schemas = {\n")
		for _, s := range rf.schemas {
			fmt.Fprintf(&b, "%s: %s,\n", literal(s.root), emitBundle(s))
		}
		b.WriteString("};\n")
	}
	if len(rf.records) > 0 {
		b.WriteString("\n// The records in ../data/, each through its model, so a record names only the fields\n")
		b.WriteString("// that matter and new() gives it the rest.\nlocal records = {\n")
		for _, m := range rf.records {
			if t := rf.recordMarks[m]; t != "" {
				b.WriteString(todoLine(t))
			}
			fmt.Fprintf(&b, "%s: [%s for r in import %s],\n", literal(m.stem), expr(recordOf(m)), literal("../data/"+m.stem+".json"))
		}
		b.WriteString("};\n")
	}
	if strings.Contains(ops.String(), "freshUuid(") {
		b.WriteString("\n" + freshUUID)
	}
	b.WriteString("\n{\n" + ops.String() + "}\n")
	return b.String()
}

// libraryImports binds the built-in libraries that a route file's operations, ops, call. It
// leaves out the libraries that every such file imports or that its flags decide.
func libraryImports(ops string) string {
	var b strings.Builder
	if strings.Contains(ops, "api.") {
		b.WriteString("local api = import 'liar/api.libsonnet';\n")
	}
	if urlCall.MatchString(ops) {
		b.WriteString("local url = import 'liar/url.libsonnet';\n")
	}
	if strings.Contains(ops, "freshUuid(") {
		b.WriteString("local uuid = import 'liar/uuid.libsonnet';\n")
	}
	return b.String()
}

// urlCall matches a call of a liar/url.libsonnet member in a route file's operations.
var urlCall = regexp.MustCompile(`\burl\.(encode|isHttp)\(`)

func emitOperation(o *operation) string {
	var b strings.Builder
	if o.summary != "" {
		fmt.Fprintf(&b, "// %s: %s\n", commented(o.key), commented(o.summary))
	} else {
		fmt.Fprintf(&b, "// %s\n", commented(o.key))
	}
	for _, t := range o.todos {
		b.WriteString(todoLine(t))
	}
	fmt.Fprintf(&b, "%s(req):\n", fieldName(o.method))
	// def is what the operation answers with, as an expression of the statuses it may answer.
	// Each keyRef is resolved below into the response it stands for.
	def := keyRef(o.defaultKey)
	var write string
	switch {
	case o.write != nil:
		def, write = emitWrite(&b, o)
	case o.single != nil:
		fmt.Fprintf(&b, "local stored = store.get(%s, %s);\n", literal(o.single.name), literal(o.single.singleton))
		fmt.Fprintf(&b, "local found = if stored == null then null else %s.new(stored);\n", o.single.model.ident)
		def = "if found == null then " + keyRef("404") + " else " + def
	case o.lookup != nil && o.stored != nil:
		l := o.lookup
		fmt.Fprintf(&b, "local stored = store.get(%s, req.path%s);\n", literal(o.stored.name), fieldAccess(l.param))
		fmt.Fprintf(&b, "local found = if %s then null else %s.new(stored);\n", absent(o.family, "stored"), l.model.ident)
		def = "if found == null then " + keyRef("404") + " else " + def
	case o.lookup != nil:
		l := o.lookup
		fmt.Fprintf(&b, "local found = std.get(api.index(records%s, %s), req.path%s);\n", fieldAccess(l.model.stem), literal(l.field), fieldAccess(l.param))
		def = "if found == null then " + keyRef("404") + " else " + def
	}
	if o.rows != nil {
		rows := expr(*o.rows)
		if len(o.rows.filters) > 0 || o.rows.sort != nil {
			fmt.Fprintf(&b, "local rows = %s;\n", rows)
			rows = "rows"
		}
		fmt.Fprintf(&b, "local page = api.page(%s, req, %s);\n", rows, literalLine(o.page.arg(o.pageKey)))
	}
	b.WriteString("local responses = {\n")
	for _, r := range o.responses {
		fmt.Fprintf(&b, "%s: %s,\n", literal(r.key), emitResponse(r))
	}
	b.WriteString("};\n")
	if len(o.callbacks) > 0 {
		emitCallbacks(&b, o)
	}
	fmt.Fprintf(&b, "local response = %s;\n", resolveKeys(o, def, write))
	b.WriteString("http.answer(req, {\nresponses: responses,\n")
	if len(o.params) > 0 {
		b.WriteString("params: [\n")
		for _, c := range o.params {
			b.WriteString(emitParam(c) + ",\n")
		}
		b.WriteString("],\n")
	}
	if o.body != nil {
		fmt.Fprintf(&b, "requestBody: %s,\n", emitBody(o.body))
	}
	b.WriteString("}, response),\n")
	return b.String()
}

// sentFields returns a request's method, headers and body as send declares them.
func sentFields(c callbackSend) []string {
	out := []string{"method: " + literal(c.method)}
	if len(c.headers) > 0 {
		parts := make([]string, len(c.headers))
		for i, h := range c.headers {
			parts[i] = literal(h.name) + ": " + expr(h.v)
		}
		out = append(out, "headers: { "+strings.Join(parts, ", ")+" }")
	}
	if c.body != nil {
		out = append(out, "body: "+expr(c.body))
	}
	return out
}

// webhooksLocals lists what lib/webhooks.libsonnet binds in the scope where a model's
// identifier is used: a helper's parameter.
var webhooksLocals = []string{"url"}

// emitWebhooks returns lib/webhooks.libsonnet: a function for each operation of the spec's
// webhooks. No route calls one until its author says which route fires it.
func emitWebhooks(f *webhooksFile) string {
	var b strings.Builder
	b.WriteString("// The requests the spec's webhooks describe: what the API sends on events of its own.\n")
	b.WriteString("// The spec gives them no URL and says in no field which request fires them, so each\n")
	b.WriteString("// is a function of the URL, for the route that should fire it to send:\n")
	b.WriteString("//\n//   local webhooks = import '../lib/webhooks.libsonnet';\n")
	fmt.Fprintf(&b, "//   ... send: [webhooks%s('http://localhost:3000/hooks')]\n", fieldAccess(f.helpers[0].name))
	b.WriteString("//\n// A listener beyond loopback needs liar serve --send-to.\n")
	if locals := emitLocals(f.uses, nil, "../model/"); locals != "" {
		b.WriteString("\n" + locals)
	}
	b.WriteString("\n{\n")
	for _, h := range f.helpers {
		if h.summary != "" {
			fmt.Fprintf(&b, "// %s\n", commented(h.summary))
		}
		b.WriteString(todoLine(h.mark))
		fields := append([]string{"url: url"}, sentFields(h.send)...)
		fmt.Fprintf(&b, "%s(url):: { %s },\n", fieldName(h.name), strings.Join(fields, ", "))
	}
	b.WriteString("}\n")
	return b.String()
}

// absent returns the Jsonnet that says the record bound to name is not one that the request
// reaches. Either the record is not stored, or a nested family's record sits under other
// parents than the path names.
func absent(f *familyPlan, name string) string {
	if f == nil || len(f.parents) == 0 {
		return name + " == null"
	}
	return fmt.Sprintf("%s == null || !(%s)", name, under(name, f.parents))
}

// emitWrite writes the locals that a write binds, and returns its default and its store
// write. The record found, where the write needs one, is the store's own. rec is the record
// stored, which is also what the operation's response shows.
func emitWrite(b *strings.Builder, o *operation) (def, write string) {
	emitSteps(b, o.steps)
	def, write = emitRecords(b, o)
	if o.write.kind == writeRemove {
		b.WriteString("local refused = refuse(found);\n")
	} else {
		b.WriteString("local refused = refuse(proposed);\nlocal rec = compute(proposed);\n")
	}
	return def, write
}

// emitRecords writes the locals that bind the record that a write finds and, except for a
// remove, the one that it proposes. It returns the write's default and its store write.
func emitRecords(b *strings.Builder, o *operation) (def, write string) {
	w := o.write
	sp := w.store
	coll := literal(sp.name)
	key := sp.key
	// A refusal comes after a record that does not exist and a key that exists. Those are
	// answered as before. The refusal stands in for the write's own default.
	def = refusedOr(keyRef(o.defaultKey))
	fields := expr(w.bodyFields())
	if sp.singleton != "" {
		at := literal(sp.singleton)
		fmt.Fprintf(b, "local found = store.get(%s, %s);\n", coll, at)
		def = ifMissing(w, def)
		write = fmt.Sprintf("{ %s: { [%s]: rec } }", coll, at)
		emitChange(b, w, fields)
		if w.kind == writePatch {
			def = patchDefault(w, def)
		}
		return def, write
	}
	at := "req.path" + fieldAccess(w.family.param)
	switch {
	case w.kind == writeCreate:
		fmt.Fprintf(b, "local fields = %s;\n", fields)
		if w.conflict != "" {
			fmt.Fprintf(b, "local found = if %s in fields then store.get(%s, std.toString(fields%s)) else null;\n", literal(key), coll, fieldAccess(key))
			def = fmt.Sprintf("if found != null then %s else %s", keyRef(w.conflict), def)
		}
		emitNow(b, sp)
		rec := createdRecord(w, "fields", mintedKey(sp, "fields"), w.keyFromBody)
		if len(w.fills) > 0 {
			emitFilled(b, rec, sp, w.fills)
		} else {
			fmt.Fprintf(b, "local proposed = %s;\n", rec)
		}
		return def, fmt.Sprintf("{ %s: { [std.toString(rec%s)]: rec } }", coll, fieldAccess(key))
	case w.kind == writeRemove:
		emitFound(b, w.family, coll, at)
		return ifMissing(w, def), fmt.Sprintf("{ %s: { [%s]: null } }", coll, at)
	case w.byBody:
		fmt.Fprintf(b, "local fields = %s;\n", fields)
		fmt.Fprintf(b, "local found = if %s in fields then store.get(%s, std.toString(fields%s)) else null;\n", literal(key), coll, fieldAccess(key))
		fmt.Fprintf(b, "local proposed = %s;\n", keptOver(mergedOver(w.kind, "fields"), w.keep))
		// A body that names no record is answered as before, and nothing is written.
		def = fmt.Sprintf("if %s in fields && found == null then %s else %s", literal(key), keyRef(w.missing), def)
		return def, fmt.Sprintf("if found == null then {} else { %s: { [std.toString(found%s)]: rec } }", coll, fieldAccess(key))
	}
	emitFound(b, w.family, coll, at)
	write = fmt.Sprintf("{ %s: { [%s]: rec } }", coll, at)
	switch w.kind {
	case writeUpsert:
		fmt.Fprintf(b, "local fields = %s;\n", fields)
		emitNow(b, sp)
		created := createdRecord(w, "fields", typed(at, keyReadAs(sp)), false)
		fmt.Fprintf(b, "local proposed = %s;\n", keptOver(fmt.Sprintf("if found == null then %s else fields", created), w.keep))
		def = refusedOr(fmt.Sprintf("if found == null then %s else %s", keyRef(w.created), keyRef(w.updated)))
		if w.missing != "" {
			// A record stored under other parents is answered as one that does not exist.
			def = fmt.Sprintf("if stored != null && found == null then %s else %s", keyRef(w.missing), def)
		}
		return def, write
	case writePatch:
		emitChange(b, w, fields)
		return patchDefault(w, ifMissing(w, def)), write
	}
	emitChange(b, w, fields)
	return ifMissing(w, def), write
}

// ifMissing returns a Jsonnet expression that answers with w's response for a missing
// record when found is null, and with def otherwise.
func ifMissing(w *writePlan, def string) string {
	return fmt.Sprintf("if found == null then %s else %s", keyRef(w.missing), def)
}

// refusedOr returns the default of a write whose refuse may turn the request down: the
// declared response for the status that refuse returns, else def.
func refusedOr(def string) string {
	return "if refused != null then responses[refused] else " + def
}

// emitSteps writes a stateful write's compute and refuse. Each is the identity until an
// author writes the write's own logic there. The marks say what the spec leaves to the
// author.
func emitSteps(b *strings.Builder, st *steps) {
	if st.checked != "" {
		run := "compute and refuse run"
		if !st.compute {
			run = "refuse runs"
		}
		fmt.Fprintf(b, "// %s only on a body %s accepts; one that breaks it is answered '%s' first.\n", run, commented(st.checked), commented(st.invalid))
	}
	switch {
	case st.computeMark == "" && len(st.refuse) == 0 && st.compute:
		b.WriteString("// Set computed fields in compute. To turn the request down, return a declared status from refuse.\n")
	case st.computeMark != "":
		b.WriteString(todoLine(st.computeMark))
	case st.compute:
		b.WriteString("// Set computed fields here.\n")
	}
	if st.compute {
		b.WriteString("local compute(rec) = rec;\n")
	}
	switch {
	case len(st.refuse) > 0:
		for _, m := range st.refuse {
			b.WriteString(todoLine(m))
		}
	case !st.compute:
		b.WriteString("// To turn the request down, return a declared status from refuse.\n")
	case st.computeMark != "":
		b.WriteString("// To turn the request down, return a declared status here.\n")
	}
	b.WriteString("local refuse(rec) = null;\n")
}

// todoLine returns one mark: a comment that says what to write at the line below it.
func todoLine(text string) string {
	return "// TODO(liar): " + commented(text) + "\n"
}

// commented returns spec text to write into a // comment, with each \r and \n a space. A line
// break would end the comment and run the rest of the text as Jsonnet in the mock. oneLine
// keeps only the first line, which suits a title; a comment keeps all of the text.
func commented(s string) string {
	return lineBreaks.Replace(s)
}

var lineBreaks = strings.NewReplacer("\r", " ", "\n", " ")

// emitFound binds found to the stored record at, or null. For a nested family, found is the
// record only if it sits under the parents that the path names, which is why stored is bound
// as well.
func emitFound(b *strings.Builder, f *familyPlan, coll, at string) {
	if f == nil || len(f.parents) == 0 {
		fmt.Fprintf(b, "local found = store.get(%s, %s);\n", coll, at)
		return
	}
	fmt.Fprintf(b, "local stored = store.get(%s, %s);\n", coll, at)
	fmt.Fprintf(b, "local found = if %s then null else stored;\n", absent(f, "stored"))
}

// emitChange binds proposed to found changed by the request, for a replace, a merge or a patch.
func emitChange(b *strings.Builder, w *writePlan, fields string) {
	switch w.kind {
	case writePatch:
		attempt := "jsonpatch.attempt(found, req.body)"
		if w.merge {
			fmt.Fprintf(b, "local fields = %s;\n", fields)
			attempt = fmt.Sprintf("if %s then %s else { doc: std.mergePatch(found, fields), 'error': null }", isJSONPatch, attempt)
		}
		fmt.Fprintf(b, "local patched = if found == null then null else %s;\n", attempt)
		// A patch may replace the whole record with a value that is not an object, which keeps
		// nothing.
		fmt.Fprintf(b, "local proposed = if patched == null || patched['error'] != null then found else if std.isObject(patched.doc) then %s else patched.doc;\n", strings.TrimPrefix(keptOver("patched.doc", w.keep), "if found == null then patched.doc else "))
	default:
		fmt.Fprintf(b, "local fields = %s;\n", fields)
		fmt.Fprintf(b, "local proposed = %s;\n", keptOver(mergedOver(w.kind, "fields"), w.keep))
	}
}

// patchDefault returns a JSON Patch's default: def, unless the patch does not apply. A patch
// that does not apply is answered with the declared status for it, and the reason is traced.
func patchDefault(w *writePlan, def string) string {
	return fmt.Sprintf("if patched != null && patched['error'] != null then std.trace('the JSON Patch does not apply: ' + patched['error'], %s) else %s", keyRef(w.invalid), def)
}

// createdRecord returns the Jsonnet for the record that a create stores from fields. It
// puts the declared defaults under fields. Over them it puts what the server sets: the key,
// where the body cannot name one or names none, the readOnly timestamps from the clock, and
// the parents from the path.
func createdRecord(w *writePlan, fields, minted string, keyFromBody bool) string {
	sp := w.store
	var parts []string
	if len(sp.defaults) > 0 {
		parts = append(parts, literalLine(sp.defaults))
	}
	parts = append(parts, fields)
	var set []string
	if sp.key != "" && !keyFromBody {
		set = append(set, fieldName(sp.key)+": "+minted)
	}
	for _, s := range sp.stamps {
		now := "now"
		if s.date {
			now = "std.substr(now, 0, 10)"
		}
		set = append(set, fieldName(s.field)+": "+now)
	}
	if w.family != nil {
		for _, p := range w.family.parents {
			set = append(set, fmt.Sprintf("%s: %s", fieldName(p.field), typed("req.path"+fieldAccess(p.param), p.typ)))
		}
	}
	if len(set) > 0 {
		parts = append(parts, "{ "+strings.Join(set, ", ")+" }")
	}
	out := strings.Join(parts, " + ")
	if sp.key != "" && keyFromBody {
		if len(parts) > 1 {
			out = "(" + out + ")"
		}
		out = fmt.Sprintf("%s + (if %s in %s then {} else { %s: %s })", out, literal(sp.key), fields, fieldName(sp.key), minted)
	}
	return out
}

// emitNow binds now, which createdRecord's stamps read, when the record has any. A field set
// to time.now() itself is evaluated again in each object derived from the record (the
// answer's Order.new(rec) and the record stored). So under --clock real the two would
// differ. A local is evaluated once.
func emitNow(b *strings.Builder, sp *storePlan) {
	if len(sp.stamps) > 0 {
		b.WriteString("local now = time.now();\n")
	}
}

// mintedKey returns the Jsonnet for the key that a create gives a record whose body names
// none.
func mintedKey(sp *storePlan, fields string) string {
	coll := literal(sp.name)
	switch sp.keyType {
	case "integer", "number":
		return "store.nextId(" + coll + ")"
	case "uuid":
		return fmt.Sprintf("freshUuid(%s, %s)", coll, fields)
	}
	return "std.toString(store.nextId(" + coll + "))"
}

// keyReadAs returns the type that an item path's parameter is read as to be a record's key.
func keyReadAs(sp *storePlan) string {
	switch sp.keyType {
	case "integer", "number":
		return sp.keyType
	}
	return "string"
}

// mergedOver returns the record that a replace or a merge stores from fields: fields
// themselves, or fields merged over the record found.
func mergedOver(kind writeKind, fields string) string {
	if kind == writeMerge {
		return "std.mergePatch(found, " + fields + ")"
	}
	return fields
}

// fieldName returns a key as an object literal names a field: bare if it is an identifier.
func fieldName(key string) string {
	if a := fieldAccess(key); strings.HasPrefix(a, ".") {
		return a[1:]
	}
	return literal(key)
}

func emitParam(c paramCheck) string {
	fields := []string{"name: " + literal(c.name), "'in': " + literal(c.in)}
	if c.required {
		fields = append(fields, "required: true")
	}
	if c.array {
		fields = append(fields, "items: "+literal(c.typ))
		if c.explode {
			fields = append(fields, "explode: true")
		} else {
			fields = append(fields, "delimiter: "+literal(c.delimiter))
		}
	} else if c.typ != "string" {
		fields = append(fields, "type: "+literal(c.typ))
	}
	if len(c.fields) > 0 {
		fields = append(fields, "fields: "+literalLine(c.fields))
	}
	schema := literalLine(c.schema)
	if len(c.deps) > 0 {
		defs := make([]string, len(c.deps))
		for i, d := range c.deps {
			defs[i] = fmt.Sprintf("%s: import %s", literal(d+".json"), literal("../schema/"+d+".json"))
		}
		schema += " + { '$defs': { " + strings.Join(defs, ", ") + " } }"
	}
	fields = append(fields, "schema: "+schema, "invalid: "+literal(c.invalid))
	return "{ " + strings.Join(fields, ", ") + " }"
}

// emitBody returns the check that an operation holds its request body to. The check names
// the schema and the status that answers a body that breaks it. It also says whether a body
// is required, may be other than JSON, or may be a JSON Patch.
func emitBody(body *bodyPlan) string {
	fields := []string{"schema: schemas" + fieldAccess(body.stem), "invalid: " + literal(body.invalid)}
	if body.required {
		fields = append(fields, "required: true")
	}
	if body.nonJSON {
		fields = append(fields, "nonJson: true")
	}
	if body.jsonPatch {
		fields = append(fields, "jsonPatch: true")
	}
	return "{ " + strings.Join(fields, ", ") + " }"
}

func emitResponse(r response) string {
	var headers string
	if len(r.headers) > 0 {
		parts := make([]string, len(r.headers))
		for i, h := range r.headers {
			parts[i] = literal(h.name) + ": " + expr(h.v)
		}
		headers = "{ " + strings.Join(parts, ", ") + " }"
	}
	switch {
	case r.shape == shapeEmpty && headers != "":
		return fmt.Sprintf("http.empty(%d, %s)", r.status, headers)
	case r.shape == shapeEmpty:
		return fmt.Sprintf("http.empty(%d)", r.status)
	case r.shape == shapeError && headers != "":
		return fmt.Sprintf("%s + { headers: %s }", errorAt(r), headers)
	case r.shape == shapeError:
		return errorAt(r)
	case r.stream != nil:
		return fmt.Sprintf("{ status: %d, headers: %s, stream: [\n%s,\n] }", r.status, headers, strings.Join(exprs(r.stream), ",\n"))
	case headers != "":
		return fmt.Sprintf("{ status: %d, headers: %s, body: %s }", r.status, headers, expr(r.body))
	}
	return fmt.Sprintf("{ status: %d, body: %s }", r.status, expr(r.body))
}

// expr returns v as Jsonnet.
func expr(v value) string {
	switch v := v.(type) {
	case litValue:
		return literal(v.v)
	case codeValue:
		return v.text
	case newValue:
		return emitNew(v)
	case locationValue:
		return locationOf(expr(v.id))
	case pickValue:
		return fmt.Sprintf("rand.pick(%s, %s)", v.seed, literalLine(v.options))
	case betweenValue:
		return fmt.Sprintf("rand.between(%s, %d, %d)", v.seed, v.lo, v.hi)
	case formatValue:
		return fmt.Sprintf("%s %% %s", literal(v.format), expr(v.n))
	case scaledValue:
		return fmt.Sprintf("%s * %d", expr(v.n), v.step)
	case labelValue:
		return literal(v.prefix) + " + " + expr(v.n)
	case stringValue:
		return "std.toString(" + expr(v.v) + ")"
	case jsonTextValue:
		if v.seq {
			return literal(recordSeparator) + " + std.manifestJsonMinified(" + expr(v.v) + ") + '\\n'"
		}
		return "std.manifestJsonMinified(" + expr(v.v) + ")"
	case objectValue:
		return emitObject(v)
	case sumValue:
		return strings.Join(exprs(v.parts), " + ")
	case arrayValue:
		return "[" + strings.Join(exprs(v.items), ", ") + "]"
	case listValue:
		return "[\n" + strings.Join(exprs(v.items), ",\n") + ",\n]"
	case wrappedValue:
		return emitWrapped(v)
	case fieldsValue:
		return emitFields(v)
	case keyedValue:
		return fmt.Sprintf("%s + { %s: %s%s }", expr(v.outer), fieldName(v.key), v.from, fieldAccess(v.key))
	case recordsValue:
		return emitRecordsValue(v)
	}
	return "null"
}

// exprs returns expr of each of vs, in order.
func exprs(vs []value) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = expr(v)
	}
	return out
}

// emitNew returns the call to v's constructor, with the fewest arguments that say what v
// holds.
func emitNew(v newValue) string {
	fields := expr(v.fields)
	switch {
	case v.seed.zero() && isEmptyObject(v.fields):
		return v.model.ident + ".new()"
	case v.seed.zero():
		return v.model.ident + ".new(" + fields + ")"
	}
	return v.model.ident + ".new(" + fields + ", " + v.seed.String() + ")"
}

func emitObject(v objectValue) string {
	var b strings.Builder
	b.WriteString("{\n")
	for _, f := range v.fields {
		fmt.Fprintf(&b, "%s: %s,\n", literal(f.name), expr(f.v))
	}
	b.WriteString("}")
	return b.String()
}

// emitRecordsValue returns the records that v names, as data/ holds them or as the store
// holds them now, then filtered and sorted as the query asks.
func emitRecordsValue(v recordsValue) string {
	records := "records" + fieldAccess(v.model.stem)
	if v.stored {
		cond := ""
		if len(v.parents) > 0 {
			cond = " if " + under("r", v.parents)
		}
		records = fmt.Sprintf("[%s for r in store.rows(%s)%s]", expr(recordOf(v.model)), literal(v.store), cond)
	}
	return sorted(filtered(records, v.filters), v.sort)
}

// filtered returns the Jsonnet for rows with only the records that filters match, through
// liar/api.libsonnet's filter.
func filtered(rows string, filters []listFilter) string {
	if len(filters) == 0 {
		return rows
	}
	parts := make([]string, len(filters))
	for i, f := range filters {
		switch {
		case !f.array:
			parts[i] = literal(f.name)
		case f.explode:
			parts[i] = fmt.Sprintf("{ name: %s, explode: true }", literal(f.name))
		default:
			parts[i] = fmt.Sprintf("{ name: %s, delimiter: %s }", literal(f.name), literal(f.delimiter))
		}
	}
	if len(parts) == 1 {
		return fmt.Sprintf("api.filter(%s, req, %s)", rows, parts[0])
	}
	return fmt.Sprintf("api.filter(%s, req, [%s])", rows, strings.Join(parts, ", "))
}

// sorted returns the Jsonnet for rows in the order that s asks for, or rows if s is nil.
func sorted(rows string, s *sortPlan) string {
	if s == nil {
		return rows
	}
	arg := map[string]any{"param": s.param}
	if s.dflt != "" {
		arg["default"] = s.dflt
	}
	if s.key != "" {
		arg["key"] = s.key
	}
	return fmt.Sprintf("api.sort(%s, req, %s)", rows, literalLine(arg))
}

// emitWrapped returns a wrapper with its records put in at their path, and with the fields
// that say what page it is computed. A field that has nothing to say, such as a next link on
// the last page, is null if its schema allows it. Otherwise it is hidden, so left out.
func emitWrapped(v wrappedValue) string {
	var b strings.Builder
	b.WriteString(expr(v.outer))
	b.WriteString(" + " + nested(v.path, ": "+expr(v.inner)))
	for _, m := range v.meta {
		if !m.optional || m.nullable {
			b.WriteString(" + " + nested(m.path, ": "+m.code))
			continue
		}
		fmt.Fprintf(&b, " + (if %s == null then %s else %s)", m.code, nested(m.path, ":: null"), nested(m.path, ": "+m.code))
	}
	return b.String()
}

// nested returns the object that sets the field at path to rest, ": x" or ":: null",
// merging into the objects above it: { _embedded+: { pets: x } }.
func nested(path []string, rest string) string {
	out := "{ " + fieldName(path[len(path)-1]) + rest + " }"
	for i := len(path) - 2; i >= 0; i-- {
		out = "{ " + fieldName(path[i]) + "+: " + out + " }"
	}
	return out
}

func isEmptyObject(v value) bool {
	lit, ok := v.(litValue)
	if !ok {
		return false
	}
	m, ok := lit.v.(map[string]any)
	return ok && len(m) == 0
}

// emitBundle returns the expression for a bundled schema/ file as a lib/ or routes/ file
// hands it to the validator. The expression is the file itself if it refers to no other,
// else the bundle of it in lib/schemas.libsonnet. The bundles are written once, there and in
// lib/bundles.json, and not in each file that checks against one. In a spec whose models
// refer to each other in a chain, each route would otherwise write out hundreds of imports,
// most of them every other route's.
func emitBundle(s bundle) string {
	out := "import " + literal("../schema/"+s.root+".json")
	if len(s.deps) > 0 {
		out = fmt.Sprintf("schemaFiles.of(%s)", literal(s.root))
	}
	if s.ignoring != "" {
		out = fmt.Sprintf("schemaFiles.ignoring(%s, %s)", out, literal(s.ignoring))
	}
	return out
}

// emitSchemas returns lib/schemas.libsonnet. It holds every schema/ file that a bundle holds.
// Where a schema refers to another, it also holds of(root), the bundle of root as the
// validator takes one. Where a request body leaves out the fields its schema marks readOnly,
// it also holds ignoring. The root goes in $defs beside the rest and not at the top. A
// schema that refers back to it then still finds it when the validator checks one part of a
// value on its own.
func emitSchemas(p *Plan) string {
	var b strings.Builder
	b.WriteString("// What a request body or a record is checked against, beside the schema/ files themselves.\n")
	b.WriteString("// liar import wrote it; it is yours to edit.\n")
	if len(p.bundled) > 0 {
		files := map[string]bool{}
		for _, fs := range p.bundled {
			for _, f := range fs {
				files[f] = true
			}
		}
		b.WriteString("//\n// The validator resolves no $ref to a file it is not handed, so of(root) hands it root's\n")
		b.WriteString("// schema and every file in root's entry of bundles.json, each found by its $id.\n\n")
		b.WriteString("local files = {\n")
		for _, f := range slices.Sorted(maps.Keys(files)) {
			fmt.Fprintf(&b, "%s: import %s,\n", literal(f), literal("../schema/"+f))
		}
		b.WriteString("};\nlocal bundles = import 'bundles.json';\n")
	}
	if p.ignoring() {
		b.WriteString("\n" + schemaKeywords)
	}
	b.WriteString("\n{\n")
	if len(p.bundled) > 0 {
		b.WriteString("of(root):: { '$ref': '#/$defs/' + root + '.json', '$defs': { [f]: files[f] for f in bundles[root] } },\n")
	}
	if p.ignoring() {
		b.WriteString(ignoringMember)
	}
	b.WriteString("}\n")
	return b.String()
}

// schemaKeywords lists the keywords of a schema whose values are schemas, by shape. These
// are the keywords that ignoring walks.
const schemaKeywords = `local schemaValued = ['items', 'additionalProperties', 'not', 'contains', 'if', 'then', 'else', 'unevaluatedItems', 'unevaluatedProperties'];
local schemaListed = ['allOf', 'anyOf', 'oneOf', 'prefixItems'];
local schemaMapped = ['properties', 'patternProperties', '$defs', 'dependentSchemas'];
`

// ignoringMember is lib/schemas.libsonnet's ignoring. It gives what a request body's schema
// is once the fields that the server sets are neither required nor checked.
const ignoringMember = `// schema with every field marked keyword neither required nor checked, at any depth. A
// readOnly field is the server's, so a request body need not send one, and one it sends is
// ignored; a writeOnly field is never served, so a record as it is served need not have one.
// A field is marked where it is declared, or by the schema file it refers to.
ignoring(schema, keyword)::
  local defs = std.get(schema, '$defs', {});
  local marked(s) =
    std.isObject(s)
    && (std.get(s, keyword) == true
        || '$ref' in s && std.isString(s['$ref']) && std.get(std.get(defs, s['$ref'], {}), keyword) == true);
  local walk(s) =
    if !std.isObject(s) then s
    else
      local props = std.get(s, 'properties', {});
      s
      + { [k]: walk(s[k]) for k in schemaValued if k in s }
      + { [k]: std.map(walk, s[k]) for k in schemaListed if k in s && std.isArray(s[k]) }
      + {
        [k]: { [n]: if k == 'properties' && marked(s[k][n]) then true else walk(s[k][n]) for n in std.objectFields(s[k]) }
        for k in schemaMapped
        if k in s && std.isObject(s[k])
      }
      + (if std.isArray(std.get(s, 'required')) then { required: [r for r in s.required if !marked(std.get(props, r))] } else {});
  walk(schema),
`

// errorAt returns the call that answers r in the shared error shape.
func errorAt(r response) string {
	if r.message != "" {
		return fmt.Sprintf("errors.at(%d, %s)", r.status, literal(r.message))
	}
	return fmt.Sprintf("errors.at(%d)", r.status)
}

// errorsLocals lists what lib/errors.jsonnet binds in the scope where the error model's
// identifier is used: at()'s parameters, and codes.
var errorsLocals = []string{"status", "message", "e", "codes"}

// ownStatuses lists the statuses that own(e) answers: liar's own errors that onError::
// shapes.
var ownStatuses = []int{400, 404, 405, 413}

func emitErrors(p *Plan) string {
	m, field, fill := p.errModel, p.errField, p.errFill
	var at, own []string
	set := func(name, atV, ownV string) {
		if name != "" {
			at = append(at, literal(name)+": "+atV)
			if ownV != "" {
				own = append(own, literal(name)+": "+ownV)
			}
		}
	}
	set(fill.code, "codes[std.toString(status)]", "codes[std.toString(e.status)]")
	set(fill.message, "message", "")
	set(fill.status, "status", "e.status")
	if field != "" {
		own = append(own, literal(field)+": e.message")
	}
	slices.Sort(at)
	slices.Sort(own)
	newOf := func(fields []string) string {
		if len(fields) == 0 {
			return m.ident + ".new()"
		}
		return fmt.Sprintf("%s.new({ %s })", m.ident, strings.Join(fields, ", "))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// The error body this API's operations share, the spec's components/schemas/%s. The\n", commented(m.name))
	if fill.message != "" {
		b.WriteString("// routes answer their errors with at(status, message), message the spec's description of\n")
		b.WriteString("// that response, so a change here changes every one of them.\n")
	} else {
		b.WriteString("// routes answer their errors with at(status), so a change here changes every one of them.\n")
	}
	b.WriteString(`//
// own(e) is the router's onError::, the same body for the errors liar answers itself: a body
// that is not JSON (400), a path or a method the spec does not declare (404, 405), a body over
// 1 MiB (413). e.message is liar's own text; e.marker, e.method and e.path say what it was
// about. liar keeps the status and marks the response Liar.
`)
	fmt.Fprintf(&b, "local %s = import '../model/%s.libsonnet';\n", m.ident, m.stem)
	if fill.code != "" {
		var codes []string
		for _, s := range errorStatuses(p) {
			codes = append(codes, fmt.Sprintf("'%d': %s", s, literal(errorCode(s))))
		}
		fmt.Fprintf(&b, "\n// Each status's %s: its name, as an identifier.\nlocal codes = { %s };\n", commented(fill.code), strings.Join(codes, ", "))
	}
	params := "status"
	if fill.message != "" {
		params = "status, message"
	}
	fmt.Fprintf(&b, "\n{\n  at(%s):: { status: status, body: %s },\n  own(e):: { body: %s },\n}\n", params, newOf(at), newOf(own))
	return b.String()
}

// errorStatuses returns the sorted statuses that lib/errors.jsonnet's codes names: own(e)'s,
// and each one that a route answers in the shared error shape.
func errorStatuses(p *Plan) []int {
	statuses := slices.Clone(ownStatuses)
	for _, rf := range p.routes {
		for _, ops := range rf.ops {
			for _, o := range ops {
				for _, r := range o.responses {
					if r.shape == shapeError {
						statuses = append(statuses, r.status)
					}
				}
			}
		}
	}
	slices.Sort(statuses)
	return slices.Compact(statuses)
}

func emitRouter(p *Plan, source, from string) string {
	var b strings.Builder
	emitRouterHeader(&b, p, source, from)
	emitRouteTable(&b, p)
	emitHidden(&b, p)
	return b.String()
}

// StatelessHeader begins the line of the router header that says the mock was imported with
// --stateless. liar test --coverage reads that line to list the spec as such a mock serves it.
const StatelessHeader = "Imported with --stateless"

// emitRouterHeader writes what the router's header says of the mock: where it came from and
// what each directory holds. liar import prints what became stateful and what did not. Each
// operation's marks are in its route file, where grep -rn 'TODO(liar)' . lists them.
func emitRouterHeader(b *strings.Builder, p *Plan, source, from string) {
	fmt.Fprintf(b, "// %s, as a mock.\n//\n", commented(p.title))
	fmt.Fprintf(b, "// liar import wrote these files from %s, once: they are yours to edit, and\n", commented(source))
	b.WriteString("// importing again replaces them only with --overwrite.\n")
	if from != "" {
		// No date. The same spec imports to the same bytes, and version control says when.
		fmt.Fprintf(b, "// %s was fetched from %s.\n", commented(source), commented(from))
	}
	b.WriteString("//\n")
	b.WriteString("//   routes/  what each operation answers, a file per tag\n")
	b.WriteString("//   model/   what a record looks like, and new(fields) to make one\n")
	b.WriteString("//   schema/  the same schemas as JSON Schema, which a request body is checked against\n")
	if len(p.data) > 0 {
		b.WriteString("//   data/    the records a list or a lookup answers, a JSON file per model\n")
	}
	var lib []string
	if len(p.data) > 0 {
		lib = append(lib, "check.libsonnet: what data/ is checked against; liar check reports it")
	}
	if p.authorize != nil {
		lib = append(lib, "authorize.libsonnet: who may call each operation, by its security")
	}
	if p.errModel != nil {
		lib = append(lib, "errors.jsonnet: the error body the operations share, and onError::")
	}
	if len(p.bundled) > 0 || p.ignoring() {
		lib = append(lib, "schemas.libsonnet: the schemas a request body is checked against")
	}
	if p.webhooks != nil {
		lib = append(lib, "webhooks.libsonnet: the requests the spec's webhooks describe")
	}
	for i, l := range lib {
		if i == 0 {
			b.WriteString("//   lib/     " + l + "\n")
		} else {
			b.WriteString("//            " + l + "\n")
		}
	}
	if p.report.Off {
		fmt.Fprintf(b, "//\n// %s: no operation keeps what a client writes.\n", StatelessHeader)
	}
	b.WriteString("//\n// What became stateful and what did not is what liar import printed. Each place left to\n")
	b.WriteString("// write is marked in the file it is about, and liar import's last line says how to list them.\n")
}

// emitRouteTable writes the table of every route file's routes. It serves them from / where
// the spec's server has no path, and under that path, as base, where it has one.
func emitRouteTable(b *strings.Builder, p *Plan) {
	imports := ""
	if len(p.stores) > 0 {
		imports = "local api = import 'liar/api.libsonnet';\n"
	}
	routes := make([]string, len(p.routes))
	for i, rf := range p.routes {
		routes[i] = fmt.Sprintf("(import %s)", literal("routes/"+rf.name+".jsonnet"))
	}
	if p.authorize != nil {
		routes = []string{"(import 'lib/authorize.libsonnet').wrap(\n" + strings.Join(routes, "\n+ ") + "\n)"}
	}
	if p.base == "" {
		if p.server != "" {
			b.WriteString("//\n")
			fmt.Fprintf(b, "// The spec's server is %s, and its paths are served from /.\n", commented(p.server))
		}
		if imports != "" {
			b.WriteString("\n" + imports + "\n")
		}
		b.WriteString(strings.Join(routes, "\n+ ") + "\n")
		return
	}
	b.WriteString("//\n")
	fmt.Fprintf(b, "// The spec's server is %s,\n", commented(p.server))
	fmt.Fprintf(b, "// so every path is served under %s, where a client configured with the spec's own\n", commented(p.base))
	b.WriteString("// base URL looks for it. Change base to serve them elsewhere.\n")
	fmt.Fprintf(b, "%slocal base = %s;\nlocal routes =\n%s;\n\n", imports, literal(p.base), strings.Join(routes, "\n+ "))
	mounted := "base + p"
	if p.rootPath {
		mounted = "if p == '/' then base else base + p"
	}
	fmt.Fprintf(b, "{ [%s]: routes[p] for p in std.objectFields(routes) }\n", mounted)
}

// emitHidden writes the fields that the router hides beside its routes, where the mock has
// them: onError::, checks:: and store::.
func emitHidden(b *strings.Builder, p *Plan) {
	if len(p.data) == 0 && p.errModel == nil {
		return
	}
	b.WriteString("+ {\n")
	if p.errModel != nil {
		b.WriteString("// What liar answers in place of its own Problem Details when a request is not one the spec\n")
		b.WriteString("// declares, hidden so it is not a route.\n")
		b.WriteString("onError:: (import 'lib/errors.jsonnet').own,\n")
	}
	if len(p.data) > 0 {
		b.WriteString("// What the records in data/ are checked against each time the mock loads, hidden so\n")
		b.WriteString("// it is not a route. liar routes and the MCP routes tool report what it finds.\n")
		b.WriteString("checks:: import 'lib/check.libsonnet',\n")
		if len(p.stores) > 0 {
			emitStore(b, p.stores)
		}
	}
	b.WriteString("}\n")
}

func emitStore(b *strings.Builder, stores []*storePlan) {
	b.WriteString("// What the stateful resources start as, and return to on a restart or when data/\n")
	b.WriteString("// changes: each collection is its data/ file's records by key. A write changes them\n")
	b.WriteString("// in memory; data/ is never written.\nstore:: {\n")
	for _, sp := range stores {
		b.WriteString(todoLine(sp.mark))
		data := literal("data/" + sp.model.stem + ".json")
		if sp.singleton != "" {
			fmt.Fprintf(b, "%s: { %s: (import %s)[0] },\n", literal(sp.name), literal(sp.singleton), data)
			continue
		}
		fmt.Fprintf(b, "%s: api.index(import %s, %s),\n", literal(sp.name), data, literal(sp.key))
	}
	b.WriteString("},\n")
}

// fieldAccess returns the index of an object by key: `.key` if it is an identifier,
// `['key']` if not.
func fieldAccess(key string) string {
	if paramName(key) == key && !jsonnetKeywords[key] {
		return "." + key
	}
	return "[" + literal(key) + "]"
}

func stringsAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// literal writes a JSON value as Jsonnet source. JSON is Jsonnet; the formatter then quotes
// and indents it the way the rest of the file is.
func literal(v any) string {
	return encode(v, "  ")
}

// literalLine returns literal's output on one line, for a short list inside a call.
func literalLine(v any) string {
	return encode(v, "")
}

func encode(v any, indent string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return "null" // only a value that decode produced reaches here, and those always encode
	}
	return strings.TrimRight(buf.String(), "\n")
}
