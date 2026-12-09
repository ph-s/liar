package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Plan holds every decision about a mock. Analysis makes the decisions from the spec before
// anything is written. Then emit turns the plan into text and decides nothing.
type Plan struct {
	title     string              // the title and version of the API, for the first line of the router
	server    string              // the first server URL of the spec, with the defaults of its variables
	base      string              // the path that every route is served under: the server's, or "" for /
	rootPath  bool                // true if some route is "/", which is served at base itself
	models    []*model            // sorted by name
	routes    []*routeFile        // sorted by name
	schemas   map[string]any      // schema/<stem>.json: one per model, one per inline request body
	errModel  *model              // what lib/errors.jsonnet answers with; nil if the errors share no shape
	errField  string              // the property of errModel that holds liar's own error message; "" drops it
	errFill   errorFill           // the properties of errModel that at() in lib/errors.jsonnet sets
	data      []*recordSet        // data/<stem>.json, sorted by model name
	bundled   map[string][]string // lib/bundles.json: the root of each bundle, and every file it hands the validator
	stores    []*storePlan        // the stateful resources, sorted by model name: the store:: field of the router
	report    Report              // what became stateful, and what did not and why
	elements  []Element           // every element of the spec, served or not
	authorize *authorizePlan      // lib/authorize.libsonnet; nil if no operation requires anything
	webhooks  *webhooksFile       // lib/webhooks.libsonnet; nil if the spec declares no webhook that liar can write
	check     []checkModel        // the models that lib/check.libsonnet knows, sorted by name; nil without data
}

// routeFile is routes/<name>.jsonnet. It holds the operations of every path that one tag or
// segment names.
type routeFile struct {
	name    string
	paths   []string                // its patterns, in the order of the sorted paths of the spec
	ops     map[string][]*operation // by pattern, in methodOrder
	schemas []bundle                // the request body schemas that its operations check, by stem
	records []*model                // the models whose data/ records it reads, by name
	errors  bool                    // true if some response answers with lib/errors.jsonnet
	store   bool                    // true if some operation reads or writes a stateful resource
	clock   bool                    // true if some create stamps a record with the clock of liar/time.libsonnet
	patch   bool                    // true if some operation applies a JSON Patch with liar/jsonpatch.libsonnet
	// recordMarks are the marks above the models in records whose data/ file is marked here.
	// Each file is marked once, in the first route file that reads it.
	recordMarks map[*model]string
	uses        uses // the models and natives that its values use, including records
}

// add serves o at pattern. The route file lists the path from its first operation on.
func (rf *routeFile) add(pattern string, o *operation) {
	if len(rf.ops[pattern]) == 0 {
		rf.paths = append(rf.paths, pattern)
	}
	rf.ops[pattern] = append(rf.ops[pattern], o)
}

func (rf *routeFile) addRecords(m *model) {
	if !slices.Contains(rf.records, m) {
		rf.records = append(rf.records, m)
	}
}

func (rf *routeFile) addSchema(b bundle) {
	if !slices.ContainsFunc(rf.schemas, func(have bundle) bool { return have.root == b.root }) {
		rf.schemas = append(rf.schemas, b)
	}
}

// bundle is schema/<root>.json as a file hands it to the validator. With deps, it includes
// every schema file that it reaches through $ref. The validator resolves nothing that it is
// not handed.
type bundle struct {
	root string
	deps []string // sorted
	// ignoring is the keyword whose fields the checked value does not have to hold. It is
	// readOnly for a request body, and writeOnly for a record as it is served. It is "" if no
	// file of the bundle marks a field with the keyword.
	ignoring string
}

// analyzer holds what analyze works out along the way. Nothing outside analyze sees it. The
// fields are grouped by the phase that fills them, in the order that analyze runs the phases.
// A phase reads only what an earlier phase filled.
type analyzer struct {
	spec *Spec

	// served holds the documents that servedSchema built, by the $ref that each was built for.
	served map[string]map[string]any

	// addModels and planModels fill these fields. routeFiles adds a schema file, and its stem, for
	// each inline request body.
	models  map[string]*model
	schemas map[string]any // schema/ file content by stem
	stems   *namer         // schema/, model/ and data/ file stems, compared without case, as a case-insensitive filesystem does

	// The shared error shape. analyze decides it before any route.
	errModel *model
	errField string
	errFill  errorFill

	// analyze fills these fields from the path entries, before it plans any GET.
	//
	// collections are the patterns that have an item path below them, such as /pets for
	// /pets/{petId}. Only the GET of such a pattern may answer a wrapped list.
	collections map[string]bool
	// itemBelow holds, for each collection pattern with an item path below it, that item path
	// as the spec writes it and the schema of its parameter. A stateless create builds its
	// Location from them.
	itemBelow map[string]itemPath

	records  recordsPlan  // filled by planRecords
	stateful statefulPlan // filled by planResources; empty if Options.Stateless is set

	// routeFiles fills these fields as it builds each operation.
	opKeys *namer
	// locations holds the creates that stay stateless and answer a Location that liar makes up.
	// The key is "METHOD path", and the value is what the report says about the create.
	locations map[string]string
	// bundled maps each root to the schema files of its bundle, including the root. It holds the
	// schema file of each request body and, once the routes are built, the schema file of each
	// data file.
	bundled map[string][]string

	// unstreamed holds the responses that have an itemSchema but do not stream. routeFiles fills
	// it.
	unstreamed []UnstreamedOp
	// callbackOps holds what the callbacks of each operation became. routeFiles fills it.
	// webhookOps holds what each webhook became. webhooks fills it.
	callbackOps []CallbackOp
	webhookOps  []WebhookOp

	// Every phase that has something to warn about fills this field.
	warnings []Warning

	// A phase reads these fields the first time it asks.
	refsOf map[string][]string // stem -> the $refs in its schema file
	// nodes is the spec as YAML nodes. It is read the first time a warning asks for a line.
	nodes     *yaml.Node
	nodesRead bool
}

// recordsPlan holds what planRecords decides: which GETs answer from records, and what the
// records of each model start as. planResources adds the one record of each singleton that it
// makes, because planRecords does not plan the GET of a singleton.
type recordsPlan struct {
	plans    map[string]*opPlan              // "get <path>" -> how it answers from records
	byModel  map[string][]any                // model name -> data/<Model>.json, for each model that a GET reads
	keys     map[string][]string             // model name -> the fields that a lookup matches its records by
	refs     map[string]map[string]recordRef // model name -> its fields that name a record of another model
	examples map[string][]any                // model name -> the records that its 2xx examples hold
}

// statefulPlan holds what planResources decides: which families of paths and which singletons
// are stateful resources, what each write on them does, and why each other operation is not
// stateful.
type statefulPlan struct {
	stores     map[string]*storePlan    // model name -> the stateful resource that the model is
	writes     map[string]*writePlan    // "<METHOD> <pattern>" -> what the operation writes
	families   map[string][]*familyPlan // pattern -> the stateful families that the pattern is a path of
	singletons map[string]*storePlan    // pattern -> the singleton served there
	familyWhy  map[string]string        // pattern -> why the family or singleton there is not stateful
	opWhy      map[string]string        // "<METHOD> <pattern>" -> why the operation writes nothing
	misses     []Miss
	stateless  []StatelessOp
}

// newAnalyzer returns an analyzer for spec with nothing worked out yet.
func newAnalyzer(spec *Spec) *analyzer {
	return &analyzer{
		spec:        spec,
		models:      map[string]*model{},
		schemas:     map[string]any{},
		stems:       newNamer(true),
		collections: map[string]bool{},
		itemBelow:   map[string]itemPath{},
		records: recordsPlan{
			plans:   map[string]*opPlan{},
			byModel: map[string][]any{},
			keys:    map[string][]string{},
			refs:    map[string]map[string]recordRef{},
		},
		stateful: statefulPlan{
			stores:     map[string]*storePlan{},
			writes:     map[string]*writePlan{},
			families:   map[string][]*familyPlan{},
			singletons: map[string]*storePlan{},
			familyWhy:  map[string]string{},
			opWhy:      map[string]string{},
		},
		opKeys:    newNamer(false),
		locations: map[string]string{},
		bundled:   map[string][]string{},
		refsOf:    map[string][]string{},
	}
}

// analyze decides everything about the mock for spec. That covers what each model, route and
// data file holds, and what each of them binds. It writes no text, and it leaves the spec as
// it was. If opts.Stateless is set, every resource stays stateless.
func analyze(spec *Spec, opts Options) (*Plan, []Warning, error) {
	a := newAnalyzer(spec)
	if err := a.addModels(); err != nil {
		return nil, nil, err
	}
	a.planModels()

	entries, err := a.pathEntries()
	if err != nil {
		return nil, nil, err
	}
	// The shared error shape is decided before any route. Every route that answers with it then
	// calls lib/errors.jsonnet instead.
	if a.errModel, err = a.sharedErrorModel(entries); err != nil {
		return nil, nil, err
	}
	if a.errModel != nil {
		a.errField = a.errorField(a.errModel)
		a.errFill = a.errorFillOf(a.errModel, a.errField)
	}
	// The collections must be known before any GET is planned, because only the GET of a
	// collection may answer a wrapped list.
	for _, e := range entries {
		if i := strings.LastIndex(e.pattern, "/"); e.why == "" && strings.HasPrefix(e.pattern[i+1:], "{") {
			a.collections[cmp.Or(e.pattern[:i], "/")] = true
			a.itemBelow[cmp.Or(e.pattern[:i], "/")] = itemPath{path: e.path, schema: a.itemParamSchema(e)}
		}
	}
	// Each phase from here fills its own part of a and reads what the earlier phases filled.
	// planRecords fills a.records. planResources fills a.stateful and the record of each
	// singleton. routeFiles fills the route files and a.locations. report reads what they found.
	if err := a.planRecords(entries); err != nil {
		return nil, nil, err
	}
	if !opts.Stateless {
		a.planResources(entries)
	}
	// A sorted list orders a tie by the key of its records. For stateful records that is the key
	// of the store, so the order is settled once the resources are.
	for _, plan := range a.records.plans {
		if plan.sort != nil {
			plan.sort.key = a.tieKey(plan.model, a.stateful.stores[plan.model.name])
		}
	}
	routes, err := a.routeFiles(entries)
	if err != nil {
		return nil, nil, err
	}
	a.patternWarnings(entries)
	if len(routes) == 0 {
		return nil, nil, fmt.Errorf("the spec has no operation liar can serve%s", warningSuffix(a.warnings))
	}
	webhooks, err := a.webhooks()
	if err != nil {
		return nil, nil, err
	}

	p := a.gather(routes, entries, opts.Stateless)
	p.webhooks = webhooks
	p.authorize = a.authorize(entries)
	if p.elements, err = a.elements(routes, entries); err != nil {
		return nil, nil, err
	}
	p.mark()
	return p, a.warnings, nil
}

// gather puts what the phases decided into the Plan. Call it once every route is planned.
func (a *analyzer) gather(routes []*routeFile, entries []pathEntry, stateless bool) *Plan {
	p := &Plan{routes: routes, schemas: a.schemas, errModel: a.errModel, bundled: a.bundled}
	if stateless {
		p.report = Report{Off: true}
	} else {
		p.report = a.report(entries)
	}
	p.report.Unstreamed = a.unstreamed
	p.report.Callbacks, p.report.Webhooks = a.callbackOps, a.webhookOps
	if p.errModel != nil {
		p.errField, p.errFill = a.errField, a.errFill
		p.report.Errors = &ErrorShape{Schema: p.errModel.name, Message: p.errField}
	}
	for _, name := range slices.Sorted(maps.Keys(a.stateful.stores)) {
		p.stores = append(p.stores, a.stateful.stores[name])
	}
	p.title = a.title()
	p.server, p.base = a.servedUnder()
	for _, rf := range routes {
		p.rootPath = p.rootPath || slices.Contains(rf.paths, "/")
	}
	for _, name := range slices.Sorted(maps.Keys(a.models)) {
		p.models = append(p.models, a.models[name])
	}
	for _, name := range slices.Sorted(maps.Keys(a.records.byModel)) {
		p.data = append(p.data, &recordSet{
			model:   a.models[name],
			records: a.records.byModel[name],
			keys:    a.records.keys[name],
			refs:    a.records.refs[name],
			schema:  a.bundle(a.models[name].stem, "writeOnly"),
		})
	}
	if len(p.data) > 0 {
		p.check = a.checkModels(slices.Sorted(maps.Keys(a.records.byModel)))
	}
	return p
}

func (a *analyzer) warn(w Warning) {
	w.Line = a.line(w.Pointer)
	a.warnings = append(a.warnings, w)
}

// routeFiles groups the operations into route files. The operations of a path stay in the
// file that its first operation names. If a path declares a method twice, routeFiles serves
// it once.
func (a *analyzer) routeFiles(entries []pathEntry) ([]*routeFile, error) {
	files := map[string]*routeFile{}
	resourceOf := map[string]string{} // pattern -> route file
	declared := map[string]bool{}     // "<pattern> <METHOD>"
	for _, e := range entries {
		if e.why != "" {
			a.warn(Warning{Pointer: pointer("paths", e.path), Op: "path " + e.path, Msg: e.why, Skipped: true})
			continue
		}
		for _, method := range e.methods {
			op := e.op(method)
			name, ok := resourceOf[e.pattern]
			if !ok {
				name = resourceFor(op, e.pattern)
				resourceOf[e.pattern] = name
			}
			rf := fileNamed(files, name)
			upper := sentAs(method)
			if declared[e.pattern+" "+upper] {
				a.warn(Warning{
					Pointer: opPointer(e.path, method),
					Op:      upper + " " + e.path,
					Msg:     "another path already declares " + upper + " " + e.pattern,
					Skipped: true,
				})
				continue
			}
			o, err := a.operation(e, method, op, a.records.plans[method+" "+e.path])
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", upper, e.path, err)
			}
			declared[e.pattern+" "+upper] = true
			rf.add(e.pattern, o)
		}
		for _, s := range e.skipped {
			a.warn(Warning{
				Pointer: pointer("paths", e.path, "additionalOperations", s.method),
				Op:      s.method + " " + e.path,
				Msg:     s.why,
				Skipped: true,
			})
		}
	}
	out := make([]*routeFile, 0, len(files))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		rf := files[name]
		rf.finish()
		out = append(out, rf)
	}
	return out, nil
}

// fileNamed returns the route file called name in files. It makes the file the first time a
// path names it.
func fileNamed(files map[string]*routeFile, name string) *routeFile {
	if rf := files[name]; rf != nil {
		return rf
	}
	rf := &routeFile{name: name, ops: map[string][]*operation{}}
	files[name] = rf
	return rf
}

// finish works out from the operations of the route file what the file imports and binds,
// sorted, and what its values use.
func (rf *routeFile) finish() {
	for _, p := range rf.paths {
		for _, o := range rf.ops[p] {
			rf.need(o)
		}
	}
	slices.SortFunc(rf.schemas, func(x, y bundle) int { return strings.Compare(x.root, y.root) })
	slices.SortFunc(rf.records, func(x, y *model) int { return strings.Compare(x.name, y.name) })
	rf.uses = newUses()
	for _, m := range rf.records {
		rf.uses.add(recordOf(m))
	}
	for _, p := range rf.paths {
		for _, o := range rf.ops[p] {
			rf.use(o)
		}
	}
}

// use adds the values that o binds and answers with to what the values of the route file use.
func (rf *routeFile) use(o *operation) {
	for _, v := range o.binds {
		rf.uses.add(v)
	}
	for _, r := range o.responses {
		if r.body != nil {
			rf.uses.add(r.body)
		}
		for _, c := range r.stream {
			rf.uses.add(c)
		}
		for _, h := range r.headers {
			rf.uses.add(h.v)
		}
	}
	for _, c := range o.callbacks {
		if c.body != nil {
			rf.uses.add(c.body)
		}
		for _, h := range c.headers {
			rf.uses.add(h.v)
		}
	}
}

// need adds what o needs to what the route file imports and binds. That is the schema that
// the request body is checked against, the data/ records that o reads, and each library that
// o calls.
func (rf *routeFile) need(o *operation) {
	if o.body != nil {
		rf.addSchema(o.body.schema)
	}
	if reads := cmp.Or(o.list, o.lookup); reads != nil && o.stored == nil {
		rf.addRecords(reads.model)
	}
	rf.errors = rf.errors || o.errors
	rf.store = rf.store || o.stored != nil || o.single != nil || o.write != nil
	if w := o.write; w != nil {
		rf.clock = rf.clock || len(w.store.stamps) > 0 && (w.kind == writeCreate || w.kind == writeUpsert)
		rf.patch = rf.patch || w.kind == writePatch
	}
}

// recordOf returns the value for one record of m in data/, as a route serves it. The value
// goes through the constructor of m, so the record names only what differs.
func recordOf(m *model) value {
	return newValue{m, codeValue{"r"}, routeSeed}
}

// bundle returns the schema file of root with every file that it reaches. It reads each file
// once. ignoring is the keyword whose fields the checked value need not hold. The bundle keeps
// it only if some file of the bundle marks a field with it.
func (a *analyzer) bundle(root, ignoring string) bundle {
	b := bundle{root: root, deps: a.closure(root)}
	if len(b.deps) > 0 {
		files := []string{root + ".json"}
		for _, d := range b.deps {
			files = append(files, d+".json")
		}
		a.bundled[root] = files
	}
	for _, stem := range append([]string{root}, b.deps...) {
		if ignoring != "" && marksAField(a.schemas[stem], ignoring) {
			b.ignoring = ignoring
			break
		}
	}
	return b
}

// marksAField reports whether any schema under v marks a field with keyword. It may also find
// a mark inside an example. That costs a route only a walk that it did not need.
func marksAField(v any, keyword string) bool {
	switch v := v.(type) {
	case map[string]any:
		for _, p := range obj(v["properties"]) {
			if obj(p)[keyword] == true {
				return true
			}
		}
		for _, c := range v {
			if marksAField(c, keyword) {
				return true
			}
		}
	case []any:
		for _, c := range v {
			if marksAField(c, keyword) {
				return true
			}
		}
	}
	return false
}

// title returns the name that the header of the router gives the API.
func (a *analyzer) title() string {
	info := obj(a.spec.root["info"])
	title := oneLine(str(info["title"]))
	if title == "" {
		title = "This API"
	}
	if v := oneLine(str(info["version"])); v != "" {
		title += " (" + v + ")"
	}
	return title
}

// servedUnder returns the first server URL of the spec, and the path that the mock serves
// every route under. That path is the path of the URL, so a client that is configured with the
// base URL of the spec reaches the routes. Only the path counts, because the mock answers on
// whatever host and port it listens on. A server variable takes its default, as the spec says
// a client does when it is given no other value. Liar uses the first server, because the spec
// gives the servers no order that a tool may rely on except that one. If the path of the first
// server cannot be served, there is no base, and liar gives a warning.
func (a *analyzer) servedUnder() (server, base string) {
	servers := asList(a.spec.root["servers"])
	if len(servers) == 0 {
		return "", ""
	}
	server, base, why := serverPath(obj(servers[0]))
	if why != "" {
		a.warn(Warning{Pointer: pointer("servers", "0", "url"), Op: "servers", Msg: why + "; every path is served from /"})
		return server, ""
	}
	for i, s := range servers[1:] {
		if _, other, why := serverPath(obj(s)); why == "" && other != base {
			a.warn(Warning{
				Pointer: pointer("servers", strconv.Itoa(i+1), "url"),
				Op:      "servers",
				Msg:     fmt.Sprintf("the servers do not share one path; every path is served under %s, the first server's", cmp.Or(base, "/")),
			})
			break
		}
	}
	return server, base
}

var serverVariable = regexp.MustCompile(`\{([^{}]*)\}`)

// serverPath returns the URL of a server with the defaults of its variables, and the path that
// a route is served under for it. The path is "" for /. why says why the server cannot be
// served under a path.
func serverPath(s map[string]any) (raw, base, why string) {
	vars := obj(s["variables"])
	missing := ""
	raw = serverVariable.ReplaceAllStringFunc(str(s["url"]), func(m string) string {
		name := m[1 : len(m)-1]
		d, ok := obj(vars[name])["default"].(string)
		if !ok && missing == "" {
			missing = name
		}
		return d
	})
	if missing != "" {
		return raw, "", fmt.Sprintf("server variable {%s} has no default", missing)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw, "", fmt.Sprintf("server URL %q does not parse: %v", raw, err)
	}
	// A relative URL is relative to the place that serves the spec. A mock can read that place
	// only as its own root.
	p := "/" + strings.Trim(u.Path, "/")
	if p == "/" {
		return raw, "", ""
	}
	if pattern, why := liarPattern(p); why != "" || pattern != p {
		return raw, "", fmt.Sprintf("the server's path %s is not one liar's router can serve literally", p)
	}
	return raw, p, ""
}

// checkModel is a model that lib/check.libsonnet knows. It holds the fields that a record of
// the model may name, which is nil if the check cannot tell. It also holds the fields that
// hold a record of another model, or a list of such records, by the name of the model. And it
// holds the fields that hold an inline object, or a list of them, by the shape of the object.
type checkModel struct {
	name   string
	fields []string
	nested map[string]any
}

// maxInlineDepth is the deepest level at which an inline object inside a model is described to
// the check. An inline object refers to nothing by name, so a spec ends it. This limit stops
// a pathological one.
const maxInlineDepth = 8

// checkModels returns the models that the records of the models in from can hold, including
// the models in from.
func (a *analyzer) checkModels(from []string) []checkModel {
	seen := map[string]bool{}
	queue := append([]string(nil), from...)
	for _, n := range from {
		seen[n] = true
	}
	for len(queue) > 0 {
		cur := a.models[queue[0]]
		queue = queue[1:]
		for _, name := range nestedModels(a.nestedFields(cur.name, a.checkProps(cur), 0)) {
			if !seen[name] {
				seen[name] = true
				queue = append(queue, name)
			}
		}
	}
	var out []checkModel
	for _, name := range slices.Sorted(maps.Keys(seen)) {
		m := a.models[name]
		props := a.checkProps(m)
		out = append(out, checkModel{name: name, fields: a.declaredFields(m.schema, props), nested: a.nestedFields(name, props, 0)})
	}
	return out
}

// nestedModels returns the models that nested names, including those inside inline objects.
func nestedModels(nested map[string]any) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(nested)) {
		switch n := nested[k].(type) {
		case string:
			out = append(out, n)
		case map[string]any:
			inner, _ := n["nested"].(map[string]any)
			out = append(out, nestedModels(inner)...)
		}
	}
	return out
}

// checkProps returns the fields that a record of m may name. These are its own fields, with
// those of allOf merged in. For a model built with oneOf or anyOf, they also include the
// fields of every alternative, including the schema that defaultMapping names, because a
// record may be any of them.
func (a *analyzer) checkProps(m *model) map[string]any {
	sm := obj(a.resolved(m.schema))
	alts := append(slices.Clone(asList(sm["oneOf"])), asList(sm["anyOf"])...)
	if d, ok := a.discriminated(sm); ok && d.fallback != nil {
		alts = append(alts, d.fallback)
	}
	if len(alts) == 0 {
		return m.props
	}
	out := maps.Clone(m.props)
	for _, alt := range alts {
		for k, v := range a.propertiesOf(alt) {
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
	}
	return out
}

// nestedFields returns the fields of props, an object named owner, whose value is a record of
// another model, or a list of such records. Each of those fields names the model. It also
// returns the fields whose value is an inline object, or a list of them. Each of those fields
// has a shape of its own, { name, fields, nested }, which the check reads as it reads a model.
func (a *analyzer) nestedFields(owner string, props map[string]any, depth int) map[string]any {
	out := map[string]any{}
	for field, s := range props {
		if n := a.recordModel(s); n != nil {
			out[field] = n.name
		} else if n := a.listModel(a.resolved(s)); n != nil {
			out[field] = n.name
		} else if shape := a.inlineShape(owner+"."+field, s, depth); shape != nil {
			out[field] = shape
		} else if sm := obj(a.resolved(s)); schemaType(sm) == "array" {
			if shape := a.inlineShape(owner+"."+field, sm["items"], depth); shape != nil {
				out[field] = shape
			}
		}
	}
	return out
}

// inlineShape returns what the check knows of s when s is an object written in place and not a
// model. That is the fields that s declares and its own nested fields, named name. It returns
// nil if s is a model, is not an object, or holds nothing that the check could find.
func (a *analyzer) inlineShape(name string, s any, depth int) map[string]any {
	sm := obj(s)
	if sm == nil || depth >= maxInlineDepth || a.modelOf(s) != nil {
		return nil
	}
	props := a.properties(s)
	if len(props) == 0 {
		return nil
	}
	fields := a.declaredFields(s, props)
	nested := a.nestedFields(name, props, depth+1)
	if fields == nil && len(nested) == 0 {
		return nil
	}
	shape := map[string]any{"name": name, "fields": nil, "nested": nested}
	if fields != nil {
		shape["fields"] = stringsAny(fields)
	}
	return shape
}

// declaredFields returns the fields that a value of s may name, from props, sorted. It
// returns nil if the check cannot tell. That is so if s names none, or if additionalProperties
// is set to anything but true. If additionalProperties is false, the validator already reports
// an extra field. If it is a schema, the object is a map, and its keys are meant. A model
// built with oneOf or anyOf may name what any alternative names, if each alternative also
// declares its fields.
func (a *analyzer) declaredFields(s any, props map[string]any) []string {
	return a.declaredFieldsAt(s, props, 0)
}

func (a *analyzer) declaredFieldsAt(s any, props map[string]any, depth int) []string {
	sm := obj(a.resolved(s))
	// An alternative that is a model built of alternatives that lead back to it names no fields.
	if sm == nil || len(props) == 0 || depth >= maxInlineDepth {
		return nil
	}
	if ap, ok := sm["additionalProperties"]; ok && ap != true {
		return nil
	}
	alts := append(slices.Clone(asList(sm["oneOf"])), asList(sm["anyOf"])...)
	if d, ok := a.discriminated(sm); ok && d.fallback != nil {
		alts = append(alts, d.fallback)
	}
	for _, alt := range alts {
		if a.declaredFieldsAt(alt, a.propertiesOf(alt), depth+1) == nil {
			return nil
		}
	}
	return slices.Sorted(maps.Keys(props))
}
