package openapi

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var methodOrder = []string{"get", "post", "put", "patch", "delete", "head", "options", "trace", "query"}

var (
	paramSegment  = regexp.MustCompile(`^\{([^{}]+)\}$`)
	paramSegments = regexp.MustCompile(`\{[^{}/]+\}`)
	statusRange   = regexp.MustCompile(`^([1-5])[xX][xX]$`)
)

// pathEntry is one of the spec's paths. It holds the route pattern the path is
// served at, or the reason the path is not served.
type pathEntry struct {
	path    string
	item    map[string]any
	pattern string
	why     string
	// methods lists the methods the path declares, in the form op reads: the fixed
	// fields in methodOrder, then the names in OpenAPI 3.2's additionalOperations.
	methods []string
	// skipped lists the additionalOperations entries that are not served, each with its reason.
	skipped []skippedOp
}

// skippedOp is a method in additionalOperations that is not served, with the reason.
type skippedOp struct{ method, why string }

// op returns the operation that e declares for method, or nil if there is none.
// The method is either the name of a fixed field or a key of additionalOperations.
func (e pathEntry) op(method string) map[string]any {
	if isFixedMethod(method) {
		return obj(e.item[method])
	}
	return obj(obj(e.item["additionalOperations"])[method])
}

func isFixedMethod(method string) bool { return slices.Contains(methodOrder, method) }

// sentAs returns the method name a request sends for method. For a fixed field it is
// the name in upper case. For an additionalOperations key it is the name as the spec
// spells it. OpenAPI 3.2 gives that key "the same capitalization that is to be sent in
// the request".
func sentAs(method string) string {
	if isFixedMethod(method) {
		return strings.ToUpper(method)
	}
	return method
}

// opPointer returns the JSON pointer to the operation for method on path, or to a
// location inside it when rest is given.
func opPointer(path, method string, rest ...string) string {
	keys := []string{"paths", path, method}
	if !isFixedMethod(method) {
		keys = []string{"paths", path, "additionalOperations", method}
	}
	return pointer(append(keys, rest...)...)
}

// declaredMethods returns the methods that item declares, in the form pathEntry.methods
// holds them, and the additionalOperations entries that it does not serve.
// An entry is served under its own name, as any method name routes. Two kinds of entry are
// not served. One is a name that no request can send. The other is a name that a fixed
// field already declares, whatever its case. OpenAPI 3.2 says the fixed field declares it,
// and a GET spelt Get is a mistake far more often than a method of its own.
func declaredMethods(item map[string]any) (methods []string, skipped []skippedOp) {
	for _, m := range methodOrder {
		if obj(item[m]) != nil {
			methods = append(methods, m)
		}
	}
	extra := obj(item["additionalOperations"])
	for _, m := range slices.Sorted(maps.Keys(extra)) {
		switch {
		case obj(extra[m]) == nil:
		case !isToken(m):
			skipped = append(skipped, skippedOp{m, "additionalOperations names " + strconv.Quote(m) + ", which is not a method name a request can send"})
		case slices.ContainsFunc(methodOrder, func(f string) bool { return strings.EqualFold(f, m) }):
			skipped = append(skipped, skippedOp{m, "additionalOperations names " + m + ", which the path's " + strings.ToLower(m) + " field declares"})
		default:
			methods = append(methods, m)
		}
	}
	return methods, skipped
}

// isToken reports whether s is a valid HTTP method name, which is a token as RFC 9110
// section 5.6.2 defines it.
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && !strings.ContainsRune("!#$%&'*+-.^_`|~", r) {
			return false
		}
	}
	return true
}

// operation is one method of one path, in the form its route file declares it.
type operation struct {
	method     string // as the router names it: GET
	key        string // operationId, else method and path; unique in the mock
	summary    string
	defaultKey string     // the response it answers with when nothing asks for another
	lookup     *opPlan    // a GET that finds one record by a path parameter, else nil
	list       *opPlan    // a GET that answers a list of records, else nil
	stored     *storePlan // the stateful resource a lookup or a list reads, or nil for data/ as it is
	family     *familyPlan
	single     *storePlan // a singleton's GET
	write      *writePlan // how it writes its resource's records, or nil
	// rows holds a list's records. api.page binds them to page before the route answers.
	// It is set when the list pages or when its wrapper reports something about the page.
	rows    *recordsValue
	page    *pagePlan
	pageKey string // the record field a cursor names a record by
	// binds lists the values that the route binds as locals before it answers. The
	// route file imports the models of these values.
	binds     []value
	params    []paramCheck
	body      *bodyPlan  // nil when the request body has no JSON schema
	responses []response // by key
	path      string     // as the spec spells it, for the report
	// todos lists the marks in the handler. Each says something the spec asks for
	// and the handler does not do.
	todos []string
	steps *steps // a stateful write's, else nil
	// callbacks lists the requests that the spec's callbacks describe. They are sent after a success.
	callbacks []callbackSend
	// errors is true if any response the operation declares was drawn in the spec's shared
	// error shape. The route file then imports lib/errors.jsonnet. Once a response is drawn
	// in that shape, errors stays true. This is needed because the default response of a GET
	// that answers from records can be drawn in that shape and then answer with the records
	// instead.
	errors bool
}

// bodyPlan describes what an operation checks a request body against.
type bodyPlan struct {
	stem     string // schemas.<stem> in the route file
	schema   bundle // schema/<stem>.json and every schema file it reaches, as the route file binds it
	name     string // the component schema's name, or "" for one the operation declares inline
	invalid  string // the declared status that answers a body breaking it
	required bool
	nonJSON  bool // a body that is not JSON is accepted unchecked
	// jsonPatch is true if the operation also takes application/json-patch+json. That
	// type is not checked against schema, which belongs to the other type. Applying the
	// patch is what checks it.
	jsonPatch bool
	// examples lists the request examples of the media type the body is checked as.
	// liar import proposes each one as an example test.
	examples []namedExample
}

// itemPath is the item path below a collection, as the spec spells it, with the schema
// of its last parameter.
type itemPath struct {
	path   string
	schema any
}

// itemParamSchema returns the schema of the parameter that the last segment of the item
// path e names, or nil if that segment names none. Either an operation of e or e itself may declare the parameter.
func (a *analyzer) itemParamSchema(e pathEntry) any {
	m := paramSegment.FindStringSubmatch(e.pattern[strings.LastIndex(e.pattern, "/")+1:])
	if m == nil {
		return nil
	}
	for _, method := range append([]string{""}, e.methods...) {
		params, err := a.parameters(e.item, e.op(method))
		if err != nil {
			continue
		}
		for _, prm := range params {
			if str(prm["in"]) == "path" && paramName(str(prm["name"])) == m[1] {
				return prm["schema"]
			}
		}
	}
	return nil
}

// createLocation returns headers with the declared Location header given a value, for a
// create that stays stateless. It returns headers unchanged if the response declares no
// Location header. The value is a path the mock serves. It is the item path with an id drawn
// from the item parameter's schema. If no item path is below the collection, as for an
// upsert, it is the request's own path. It is never drawn from the header's own schema,
// which says only that the value is a string. The report says the id names no record.
func (a *analyzer) createLocation(e pathEntry, method string, r responseInfo, headers []header) []header {
	if method != "post" || r.status != 200 && r.status != 201 || strings.HasPrefix(e.pattern[strings.LastIndex(e.pattern, "/")+1:], "{") {
		return headers
	}
	at := slices.IndexFunc(headers, func(h header) bool { return strings.EqualFold(h.name, "Location") })
	if at < 0 {
		return headers
	}
	collection := e.pattern
	item, below := a.itemBelow[collection]
	op := "POST " + e.path
	if !below {
		a.locations[op] = "its Location is the request's own path, where no record is"
		headers[at].v = codeValue{requestPath}
		return headers
	}
	schema := item.schema
	if schema == nil {
		schema = map[string]any{"type": "string"}
	}
	id, _ := drawer{a: a}.value(schema, routeSeed.derive(1), "id", 0)
	a.locations[op] = "its Location is " + item.path + " with an id drawn from its parameter's schema, which names no record"
	headers[at].v = locationValue{id}
	return headers
}

// pathEntries returns the spec's paths in sorted order. Each path is resolved and has
// its route pattern.
func (a *analyzer) pathEntries() ([]pathEntry, error) {
	paths := obj(a.spec.root["paths"])
	out := make([]pathEntry, 0, len(paths))
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		item, err := a.spec.deref(paths[p])
		if err != nil {
			return nil, fmt.Errorf("paths.%s: %w", p, err)
		}
		pattern, why := liarPattern(p)
		methods, skipped := declaredMethods(item)
		out = append(out, pathEntry{path: p, item: item, pattern: pattern, why: why, methods: methods, skipped: skipped})
	}
	sameShape(out)
	return out, nil
}

// sameShape marks as not served each path that differs from another path only in the
// names of its parameters, such as /v13/deployments/{id} and /v13/deployments/{idOrUrl}.
// liar's router matches a parameter by its place, not its name. It cannot tell the
// two apart, and a router that holds both does not load. The path with the most
// operations is served. If there is a tie, the first path is served.
func sameShape(entries []pathEntry) {
	ops := func(e pathEntry) int { return len(e.methods) }
	kept := map[string]int{} // shape -> index of the entry served
	for i, e := range entries {
		if e.why != "" {
			continue
		}
		shape := paramSegments.ReplaceAllString(e.pattern, "{}")
		j, seen := kept[shape]
		if !seen {
			kept[shape] = i
			continue
		}
		// The same pattern twice, such as /number and /number/, is one route. routeFiles
		// serves each method of it once.
		if entries[j].pattern == e.pattern {
			continue
		}
		served, left := j, i
		if ops(e) > ops(entries[j]) {
			kept[shape] = i
			served, left = i, j
		}
		entries[left].why = fmt.Sprintf("it differs from %s only in its parameters' names, and liar's router matches a parameter by its place, so only %s is served", entries[served].path, entries[served].path)
	}
}

// liarPattern returns the route pattern for an OpenAPI path. If there is no pattern, it
// returns an empty pattern and the reason.
func liarPattern(p string) (string, string) {
	segs := strings.Split(strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/"), "/")
	if !strings.HasPrefix(p, "/") {
		return "", "it does not start with /"
	}
	if p == "/" || p == "" {
		return "/", ""
	}
	seen := map[string]bool{}
	out := make([]string, len(segs))
	for i, s := range segs {
		if s == "" {
			return "", "it has an empty segment"
		}
		if m := paramSegment.FindStringSubmatch(s); m != nil {
			name := paramName(m[1])
			if seen[name] {
				return "", fmt.Sprintf("two of its parameters are both {%s} once spelled as liar names them", name)
			}
			seen[name] = true
			out[i] = "{" + name + "}"
			continue
		}
		if strings.ContainsAny(s, "{}") {
			return "", fmt.Sprintf("segment %q mixes a parameter with text, and liar's router matches a parameter only as a whole segment", s)
		}
		out[i] = s
	}
	return "/" + strings.Join(out, "/"), ""
}

// paramName returns s as a path parameter name that liar's router accepts. The name
// holds only letters, digits and '_'.
func paramName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '_' || r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	n := b.String()
	if n == "" || n[0] >= '0' && n[0] <= '9' {
		n = "_" + n
	}
	return n
}

// resourceFor returns the name of the route file for an operation's path. It is the
// operation's first tag, or the first literal segment of the path if there is no tag.
func resourceFor(op map[string]any, pattern string) string {
	if tags := asList(op["tags"]); len(tags) > 0 && str(tags[0]) != "" {
		return resourceName(str(tags[0]))
	}
	for s := range strings.SplitSeq(strings.TrimPrefix(pattern, "/"), "/") {
		if s != "" && !strings.HasPrefix(s, "{") {
			return resourceName(s)
		}
	}
	return "root"
}

// sharedErrorModel returns the component schema that at least two error responses answer
// with. If several schemas qualify, it returns the most used one. This is the spec's
// shared error shape, which goes in lib/errors.jsonnet. It returns nil if there is none.
func (a *analyzer) sharedErrorModel(entries []pathEntry) (*model, error) {
	uses := map[string]int{}
	for _, e := range entries {
		for _, method := range e.methods {
			names, err := a.errorModels(e.path, method, obj(e.op(method)["responses"]))
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				uses[name]++
			}
		}
	}
	var best *model
	bestUses := 1
	for _, name := range slices.Sorted(maps.Keys(uses)) {
		if uses[name] > bestUses {
			best, bestUses = a.models[name], uses[name]
		}
	}
	return best, nil
}

// errorModels returns the name of the model that each error response of method on path
// answers with. A response counts only if it answers in JSON and gives no example to
// answer with instead.
func (a *analyzer) errorModels(path, method string, responses map[string]any) ([]string, error) {
	var names []string
	for _, code := range slices.Sorted(maps.Keys(responses)) {
		if code != "default" && !strings.HasPrefix(code, "4") && !strings.HasPrefix(code, "5") {
			continue
		}
		resp, err := a.spec.deref(responses[code])
		if err != nil {
			return nil, fmt.Errorf("paths.%s.%s.responses.%s: %w", path, method, code, err)
		}
		_, media, isJSON := pickMedia(obj(resp["content"]))
		if _, has := exampleOf(a.spec, media, isJSON); !isJSON || has {
			continue
		}
		if m := a.modelOf(media["schema"]); m != nil {
			names = append(names, m.name)
		}
	}
	return names, nil
}

// opKey returns the name of an operation inside generated files. It is the operationId,
// or the method and path if there is no operationId.
func (a *analyzer) opKey(method, path string, op map[string]any) string {
	base := str(op["operationId"])
	if base == "" {
		base = method + "_" + strings.NewReplacer("{", "", "}", "", "/", "_").Replace(strings.Trim(path, "/"))
	}
	return a.opKeys.unique(paramName(base))
}

// operation decides everything about one operation: its key, its request body, and what
// each of its responses answers with. The imports of its route file follow from these
// decisions and are set in finish.
func (a *analyzer) operation(e pathEntry, method string, op map[string]any, plan *opPlan) (*operation, error) {
	path := e.path
	o := &operation{
		method:  sentAs(method),
		key:     a.opKey(method, path, op),
		summary: oneLine(str(op["summary"])),
		path:    path,
	}
	rs, err := a.declaredResponses(op)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", o.method, path, err)
	}
	for _, code := range rs.skipped {
		a.warn(Warning{
			Pointer: opPointer(path, method, "responses", code),
			Op:      o.method + " " + path,
			Msg:     "response " + code + " skipped: liar serves statuses 200 to 599",
		})
	}
	o.defaultKey = rs.dflt

	if o.params, err = a.paramChecks(e.item, op, e.pattern, rs.has); err != nil {
		return nil, fmt.Errorf("%s %s: %w", o.method, path, err)
	}
	body, bodyModel, err := a.requestBody(o.key, invalidKey(rs.has), op)
	if err != nil {
		return nil, err
	}
	o.body = body

	// A GET that answers from records gets its body here. The default response answers with it.
	var fromRecords value
	if plan != nil {
		fromRecords = a.readRecords(o, e.pattern, plan)
	}
	if sp := a.stateful.singletons[e.pattern]; sp != nil && method == "get" {
		o.single = sp
		o.binds = append(o.binds, recordOf(sp.model))
	}
	// A write answers with the record it stores. Any other operation whose request body
	// is the model of its response echoes the fields of the body.
	var echo *model
	if o.write = a.stateful.writes[o.method+" "+e.pattern]; o.write != nil {
		for _, f := range o.write.fills {
			o.binds = append(o.binds, f.v)
		}
	} else {
		echo = bodyModel
	}
	o.responses = a.answers(o, e, method, rs, plan, fromRecords, echo)
	if o.callbacks, err = a.callbacks(opAt{path, method}, op, o); err != nil {
		return nil, fmt.Errorf("%s %s: %w", o.method, path, err)
	}
	if o.todos, err = a.undone(e, op, o.list, queryRead(o.callbacks)); err != nil {
		return nil, fmt.Errorf("%s %s: %w", o.method, path, err)
	}
	if o.write == nil && slices.Contains([]string{"POST", "PUT", "PATCH", "DELETE"}, o.method) && !a.optedOut(e, bodyModel) {
		o.todos = append(o.todos, statelessMark)
	}
	if o.write != nil {
		o.steps = o.stepsOf(rs)
	}
	return o, nil
}

// answers returns the responses of o, one for each response in rs. Each is as the spec
// describes it, with these exceptions:
//   - The default response answers with fromRecords if plan reads records.
//   - The default response echoes the request body if echo is the model of that body.
//   - A 2xx response of a singleton's GET or of a stateful write answers with the record.
//   - A stateless create's Location is a path that the mock serves.
func (a *analyzer) answers(o *operation, e pathEntry, method string, rs opResponses, plan *opPlan, fromRecords value, echo *model) []response {
	// The echoed fields are the body's fields over the model. A readOnly field is left
	// out, because the server and not the client says what it holds.
	var echoFields value
	if echo != nil {
		echoFields = fieldsValue{ignore: echo.readOnly}
	}
	at := opAt{e.path, method}
	var out []response
	for _, r := range rs.list {
		var echoed *model
		if r.key == rs.dflt {
			echoed = echo
		}
		resp := a.response(at, r, echoed, echoFields)
		o.errors = o.errors || resp.shape == shapeError
		switch {
		case r.key == rs.dflt && plan != nil:
			resp = o.recordsAnswer(resp, plan, fromRecords)
		case o.single != nil && r.status >= 200 && r.status < 300:
			resp = a.storedAnswer(resp, r, o.single, "found", true)
		case o.write != nil && r.status >= 200 && r.status < 300:
			resp = a.writeAnswer(resp, r, o.write)
		}
		if o.write == nil {
			resp.headers = a.createLocation(e, method, r, resp.headers)
		}
		out = append(out, resp)
	}
	return out
}

// readRecords decides how o reads records. The operation o is a GET at pattern that
// plan answers from records. It reads them as a list or as a lookup. It reads from the
// store if the model of plan is a stateful resource, and from data/ otherwise. It
// returns the value that the default response answers with.
func (a *analyzer) readRecords(o *operation, pattern string, plan *opPlan) value {
	o.stored = a.stateful.stores[plan.model.name]
	if !plan.list {
		o.lookup = plan
		if o.stored != nil {
			o.binds = append(o.binds, recordOf(plan.model))
			if f := a.familyAt(pattern, true); f != nil && f.store == o.stored {
				o.family = f
			}
		}
		return codeValue{"found"}
	}
	o.list = plan
	rows := recordsValue{model: plan.model, filters: plan.filters, stored: o.stored != nil, sort: plan.sort}
	if o.stored != nil {
		rows.store = o.stored.name
	}
	if f := a.familyAt(pattern, false); f != nil && f.store == o.stored {
		o.family = f
		rows.parents = f.parents
	}
	if plan.page == nil && len(plan.meta) == 0 {
		return rows
	}
	o.rows = &rows
	o.page = plan.page
	if o.page == nil {
		o.page = &pagePlan{}
	}
	o.pageKey = a.recordKey(plan.model, o.stored)
	o.binds = append(o.binds, rows)
	return codeValue{"page.items"}
}

// recordsAnswer returns resp, the default response of a GET that answers from records,
// changed to answer with from instead of the drawn body. If the spec wraps the records,
// from goes inside the wrapper. For a paged list, the headers describe the page.
func (o *operation) recordsAnswer(resp response, plan *opPlan, from value) response {
	outer := resp.body
	resp.shape = shapeBody
	resp.body = from
	if plan.wrap != nil {
		resp.body = wrappedValue{outer: outer, path: plan.wrap, inner: from, meta: plan.meta}
	}
	if o.page == nil {
		return resp
	}
	for i, h := range resp.headers {
		if code := pageHeader(h.name); code != "" {
			resp.headers[i].v = codeValue{code}
		}
	}
	return resp
}

// writeAnswer returns resp, a 2xx response of a stateful write, changed to answer with
// the record that w stored. For a remove it answers with the record that was removed.
// A 201 from a create or an upsert also gets a Location header that names the record.
func (a *analyzer) writeAnswer(resp response, r responseInfo, w *writePlan) response {
	from := "rec"
	if w.kind == writeRemove {
		from = "found"
	}
	resp = a.storedAnswer(resp, r, w.store, from, false)
	if r.status != 201 || w.kind != writeCreate && w.kind != writeUpsert {
		return resp
	}
	loc := codeValue{locationOf("rec" + fieldAccess(w.store.key))}
	if w.kind == writeUpsert {
		loc = codeValue{requestPath}
	}
	resp.headers = withHeader(resp.headers, "Location", loc)
	return resp
}

// recordKey returns the field that names a record of m. A list needs it to page by a
// cursor or to order a tie. It is the key of the stateful resource. If there is none, it
// is the one field that a lookup finds the records of m by. Otherwise it is id.
func (a *analyzer) recordKey(m *model, stored *storePlan) string {
	if stored != nil {
		return stored.key
	}
	if keys := a.records.keys[m.name]; len(keys) == 1 {
		return keys[0]
	}
	return "id"
}

// tieKey returns the field that a sorted list of m uses to order a tie. It is the
// recordKey. It returns "" if the recordKey is not a field to sort by, and then a tie
// keeps the order of the records.
func (a *analyzer) tieKey(m *model, stored *storePlan) string {
	if key := a.recordKey(m, stored); a.sortable(m, key) {
		return key
	}
	return ""
}

// storedAnswer returns resp changed to answer with the record of sp that is bound to from.
// This applies if the schema of resp holds a record, as recordBody describes. Otherwise
// it returns resp as it was drawn.
func (a *analyzer) storedAnswer(resp response, r responseInfo, sp *storePlan, from string, rendered bool) response {
	if v := a.recordBody(r, sp, from, rendered, resp.body); v != nil {
		resp.shape = shapeBody
		resp.body = v
	}
	return resp
}

// recordBody returns the body that a 2xx response of an operation on a stateful resource
// answers with. It applies when the schema is a record of the resource, bare or wrapped,
// or an object that names a record by its key. The body is the record that is bound to
// from. The record goes through the model, unless rendered is true and it already did.
// The record goes inside base, which is the response as it would otherwise be drawn.
// It returns nil for any other response.
func (a *analyzer) recordBody(r responseInfo, sp *storePlan, from string, rendered bool, base value) value {
	_, media, isJSON := pickMedia(obj(r.resp["content"]))
	if !isJSON || media["schema"] == nil {
		return nil
	}
	schema := media["schema"]
	var inner value = codeValue{from}
	if !rendered {
		inner = newValue{sp.model, codeValue{from}, routeSeed}
	}
	if wrap, ok := a.recordAt(schema, sp.model); ok {
		if wrap == nil {
			return inner
		}
		return wrappedValue{outer: base, path: wrap, inner: inner}
	}
	if sp.key != "" && base != nil && a.isObjectish(schema) && a.properties(schema)[sp.key] != nil {
		return keyedValue{outer: base, key: sp.key, from: from}
	}
	return nil
}

// withHeader returns headers with the header name set to v. It replaces the declared
// header, or adds one if there is none, sorted by name with Content-Type first. It changes headers in place,
// which is safe because only the response that headers was built for holds it.
func withHeader(headers []header, name string, v value) []header {
	for i, h := range headers {
		if strings.EqualFold(h.name, name) {
			headers[i].v = v
			return headers
		}
	}
	headers = append(headers, header{name, v})
	slices.SortStableFunc(headers, func(x, y header) int {
		// Content-Type stays first, as response writes it.
		switch {
		case x.name == "Content-Type":
			return -1
		case y.name == "Content-Type":
			return 1
		}
		return strings.Compare(x.name, y.name)
	})
	return headers
}

// requestBody returns the plan for the request body of an operation, if the body has a
// JSON schema. It also returns the model that the schema is, if an echo can be built
// from it. An inline schema gets a schema/ file of its own.
func (a *analyzer) requestBody(key, invalid string, op map[string]any) (*bodyPlan, *model, error) {
	rb, err := a.spec.deref(op["requestBody"])
	if err != nil || rb == nil {
		return nil, nil, err
	}
	content := obj(rb["content"])
	mt, media, isJSON := pickMedia(content)
	// A JSON Patch is checked by applying it. So a body that may be a patch is checked
	// against the schema of the other JSON type of the operation, if there is one.
	patch := false
	for _, k := range slices.Sorted(maps.Keys(content)) {
		if isPatchMedia(k) {
			patch = true
		} else if isPatchMedia(mt) && isJSONMedia(k) {
			mt, media = k, obj(content[k])
		}
	}
	if !isJSON || media["schema"] == nil {
		return nil, nil, nil
	}
	body := &bodyPlan{invalid: invalid, jsonPatch: patch && !isPatchMedia(mt)}
	body.required, _ = rb["required"].(bool)
	// Use only the examples of the media type. The examples of a schema are of one field
	// or one record, and a client does not send them as a request.
	body.examples = examplesOf(a.spec, media, true)
	body.nonJSON = offersNonJSON(content)

	raw := media["schema"]
	m := a.modelOf(raw)
	if m != nil {
		body.stem, body.name = m.stem, m.name
	} else {
		converted, err := a.toJSONSchema(raw, 0)
		if err != nil {
			return nil, nil, fmt.Errorf("request body schema: %w", err)
		}
		body.stem = a.stems.unique(fileStem(key + "Body"))
		a.schemas[body.stem] = schemaFile(body.stem, converted)
	}
	body.schema = a.bundle(body.stem, "readOnly")
	if m != nil && !m.objectish {
		m = nil
	}
	return body, m, nil
}

// offersNonJSON reports whether a request body's content names a media type that is neither
// JSON nor */*.
func offersNonJSON(content map[string]any) bool {
	for mt := range content {
		if !isJSONMedia(mt) && mt != "*/*" {
			return true
		}
	}
	return false
}

// isPatchMedia reports whether mt is the media type application/json-patch+json.
func isPatchMedia(mt string) bool {
	return mediaBase(mt) == "application/json-patch+json"
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}
