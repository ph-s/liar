package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// An element is one thing that a spec declares and that a mock covers or does not cover.
// `liar test --coverage` counts elements. The import lists all of them, the ones it serves and
// the ones it cannot serve. The import names a part of the spec that the mock leaves out, so
// that the part is named and not dropped.

// ElementKind is the kind of an element.
type ElementKind string

const (
	KindOperation ElementKind = "operation"
	KindResponse  ElementKind = "response"
	KindBody      ElementKind = "request body"
	KindParameter ElementKind = "parameter"
	KindSecurity  ElementKind = "security"
	KindVariation ElementKind = "variation"
	KindRelation  ElementKind = "relation"
	KindList      ElementKind = "list"
	KindCallback  ElementKind = "callback"
	KindWebhook   ElementKind = "webhook"
	KindLink      ElementKind = "link"
)

// Element is one element of the spec.
type Element struct {
	Kind ElementKind
	// Op is the operation that the element belongs to (POST /accounts), the model for a
	// variation or a relation (Pet), or the webhook's name.
	Op string
	// Name tells the element apart from the operation's other elements of its kind. Examples
	// are 422 application/json, query status and status=sold. It is "" for an operation.
	Name string
	// Pointer and Line say where the spec declares the element. Line is 0 if no line can be
	// read from the spec.
	Pointer string
	Line    int
	// File is where what covers the element is written: the route file for code, data/ for a
	// record.
	File string
	// Need is what a record or a request must hold to show the element. It is read from the
	// spec.
	Need string
	// Unserved is the reason liar cannot serve the element. Such an element is outside the
	// total.
	Unserved string
	// Status is a response's status. It is 0 for default and for any other kind. MediaType is
	// the media type of a response or of a request body.
	Status    int
	MediaType string
	// Schema is the JSON Schema document that the body of a JSON response is held to. For an
	// alternative, it is the document that a record of the alternative holds. It is nil
	// otherwise.
	Schema map[string]any

	// The next fields hold what a request or a record must hold to show the element, as the
	// check reads them.
	//
	// Method and Pattern describe the request that shows an operation's elements. Method is the
	// method that the request sends. Pattern is the route pattern that liar's router matches,
	// below Result.Base.
	Method  string
	Pattern string
	// In is a parameter's location. Field is a parameter's name, the field of a variation or a
	// relation, or a webhook's helper in lib/webhooks.libsonnet. Value is the value that a
	// variation shows when Absent is false. When Absent is true, a record shows the variation
	// with Field left out.
	In     string
	Field  string
	Value  any
	Absent bool
	// Params are the query parameters that show a list element. Any one of them is enough.
	// Wrap is where a list's records are in the body of its answer, or nil for the body
	// itself. Size is the list's page size parameter, or "" if it has none.
	Params []string
	Wrap   []string
	Size   string
	// Target is the operation that a link names, written as Op writes one.
	Target string
	// Sends is the method that a callback or a webhook is sent with.
	Sends string
	// Preferable says that a request asking for the response with Prefer: code= shows it, as
	// well as a request that the mock answers with it on its own. It is for a status that is
	// not a route's own logic (a 5xx, 401, 403, 429 or a transport status), where the spec
	// states no condition that a request can meet. Without it, the check would reward a trigger
	// made up for the mock, which no client sends.
	Preferable bool
}

// ID returns a one-line name for the element: its kind, operation and name.
func (e Element) ID() string {
	s := string(e.Kind) + " " + e.Op
	if e.Name != "" {
		s += " " + e.Name
	}
	return s
}

// collector gathers the elements of a spec: what the phases of analyze decided, and where each
// operation's elements are covered.
type collector struct {
	a       *analyzer
	entries []pathEntry
	fileOf  map[string]string     // pattern -> its route file
	opOf    map[string]*operation // "<pattern> <METHOD>"
	out     []Element
}

func (c *collector) add(els ...Element) {
	for _, e := range els {
		e.Line = c.a.line(e.Pointer)
		c.out = append(c.out, e)
	}
}

// elements returns every element of the spec. The order is path order, then method order, then
// the models' elements, the callbacks' and the webhooks'. routes are the planned route files.
// entries are all the paths.
func (a *analyzer) elements(routes []*routeFile, entries []pathEntry) ([]Element, error) {
	c := &collector{a: a, entries: entries, fileOf: map[string]string{}, opOf: map[string]*operation{}}
	for _, rf := range routes {
		for _, p := range rf.paths {
			c.fileOf[p] = "routes/" + rf.name + ".jsonnet"
			for _, o := range rf.ops[p] {
				c.opOf[p+" "+o.method] = o
			}
		}
	}
	for _, e := range entries {
		if err := c.path(e); err != nil {
			return nil, err
		}
	}
	c.resolveLinks()
	models, err := a.modelElements()
	if err != nil {
		return nil, err
	}
	c.add(models...)
	c.callbacks()
	c.webhooks()
	return c.out, nil
}

// path adds the elements of each operation that e declares, whether served or not.
func (c *collector) path(e pathEntry) error {
	methods, skipped := declaredMethods(e.item)
	for _, s := range skipped {
		c.add(Element{Kind: KindOperation, Op: s.method + " " + e.path, Pointer: opPointer(e.path, s.method), Unserved: s.why})
	}
	for _, method := range methods {
		name := sentAs(method) + " " + e.path
		ptr := opPointer(e.path, method)
		o := c.opOf[e.pattern+" "+sentAs(method)]
		switch {
		case e.why != "":
			c.add(Element{Kind: KindOperation, Op: name, Pointer: ptr, Unserved: e.why})
		case o == nil:
			c.add(Element{Kind: KindOperation, Op: name, Pointer: ptr, Unserved: "another path already declares " + sentAs(method) + " " + e.pattern})
		default:
			if err := c.operation(e, method, o); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return nil
}

// operation adds a served operation and its elements. Each element carries the request that
// shows it.
func (c *collector) operation(e pathEntry, method string, o *operation) error {
	s := opSite{e: e, method: method, op: e.op(method), o: o, name: sentAs(method) + " " + e.path, file: c.fileOf[e.pattern]}
	els := []Element{{Kind: KindOperation, Op: s.name, Pointer: s.at(), File: s.file, Need: "a request to it"}}
	for _, part := range []func() ([]Element, error){c.a.responseElements(s), c.a.bodyElements(s), c.a.paramElements(s)} {
		more, err := part()
		if err != nil {
			return err
		}
		els = append(els, more...)
	}
	els = append(els, c.a.securityElements(s)...)
	els = append(els, listElements(s)...)
	for _, el := range els {
		el.Method, el.Pattern = sentAs(method), e.pattern
		c.add(el)
	}
	return nil
}

// resolveLinks names the operation that each link names, in the form that an element's Op
// uses. If no operationId of the spec matches, it marks the link as unserved.
func (c *collector) resolveLinks() {
	named := map[string]string{}
	for _, e := range c.entries {
		for _, method := range e.methods {
			if id := str(e.op(method)["operationId"]); id != "" {
				named[id] = sentAs(method) + " " + e.path
			}
		}
	}
	for i := range c.out {
		el := &c.out[i]
		if el.Kind != KindLink {
			continue
		}
		target := named[el.Target]
		if target == "" {
			el.Unserved = "it names " + el.Target + ", which is no operationId of the spec; an operationRef is not followed"
			continue
		}
		el.Target = target
		el.Need = "a request to " + target + " with what the " + strings.Fields(el.Name)[0] + " answer of " + el.Op + " gives it, after it"
	}
}

// callbacks adds each request that an operation's callbacks describe. A request to the
// operation whose answer sends the callback shows it.
func (c *collector) callbacks() {
	for _, cb := range c.a.callbackOps {
		el := Element{Kind: KindCallback, Op: cb.Op, Name: cb.Name, Sends: cb.Method, Unserved: cb.Why,
			Need: "a request to " + cb.Op + " answered " + cb.After + ", whose answer sends " + cb.Method + " " + cb.URL}
		if cb.Method != "" {
			el.Name += " " + cb.Method
		}
		if m, path, ok := strings.Cut(cb.Op, " "); ok {
			method := m
			if isFixedMethod(strings.ToLower(m)) {
				method = strings.ToLower(m)
			}
			el.Pointer = opPointer(path, method, "callbacks", cb.Name)
			if i := slices.IndexFunc(c.entries, func(e pathEntry) bool { return e.path == path }); i >= 0 {
				el.File, el.Method, el.Pattern = c.fileOf[c.entries[i].pattern], m, c.entries[i].pattern
			}
		}
		c.add(el)
	}
}

// webhooks adds each operation of the spec's webhooks. A route that sends the webhook shows
// it.
func (c *collector) webhooks() {
	for _, w := range c.a.webhookOps {
		el := Element{Kind: KindWebhook, Op: w.Name, Name: w.Method, Pointer: pointer("webhooks", w.Name, strings.ToLower(w.Method)),
			File: "lib/webhooks.libsonnet", Unserved: w.Why, Field: w.Helper, Sends: w.Method}
		if w.Helper != "" {
			el.Need = "a route that sends webhooks." + w.Helper + "(url), and a request to it"
		}
		c.add(el)
	}
}

// opSite is one served operation. Its elements are read from it.
type opSite struct {
	e          pathEntry
	method     string
	op         map[string]any
	o          *operation
	name, file string
}

func (s opSite) at(rest ...string) string { return opPointer(s.e.path, s.method, rest...) }

// responseElements returns a function that lists an operation's responses, by status and media
// type, and their links. A response is unserved if liar cannot serve it, or if another response
// with the same key answers for it.
func (a *analyzer) responseElements(s opSite) func() ([]Element, error) {
	return func() ([]Element, error) {
		raw := obj(s.op["responses"])
		var out []Element
		seen := map[string]string{} // served key -> the code that declared it first
		for _, code := range slices.Sorted(maps.Keys(raw)) {
			k, status := responseKey(code)
			el := Element{Kind: KindResponse, Op: s.name, Name: code, Pointer: placed(raw[code], s.at("responses", code)), File: s.file, Status: status}
			switch {
			case k != "default" && (status < 200 || status > 599):
				el.Unserved = "liar serves statuses 200 to 599"
				out = append(out, el)
			case seen[k] != "":
				el.Unserved = code + " is answered as " + seen[k] + ", which the operation also declares"
				out = append(out, el)
			default:
				seen[k] = code
				more, err := a.responseOf(s, el, raw[code], k)
				if err != nil {
					return nil, fmt.Errorf("responses.%s: %w", code, err)
				}
				out = append(out, more...)
			}
		}
		return out, nil
	}
}

// responseOf returns the elements of one served response: one for each media type, or one if
// the response has no content, then one for each link.
func (a *analyzer) responseOf(s opSite, el Element, raw any, key string) ([]Element, error) {
	resp, err := a.spec.deref(raw)
	if err != nil {
		return nil, err
	}
	el.Need = responseNeed(s.o, key, str(resp["description"]))
	if el.Status >= 400 && !slices.Contains(refusable, el.Status) {
		el.Preferable = true
		el.Need = "a request it answers " + key + "; the spec gives no condition a request can meet, so Prefer: code=" + strconv.Itoa(el.Status) + " shows it"
	}
	content := obj(resp["content"])
	var out []Element
	if len(content) == 0 {
		out = append(out, el)
	}
	picked, _, _ := pickMedia(content)
	for _, mt := range slices.Sorted(maps.Keys(content)) {
		mel := el
		mel.Name, mel.MediaType, mel.Pointer = el.Name+" "+mt, mt, el.Pointer+"/content/"+escape(mt)
		if media := obj(content[mt]); isJSONMedia(mt) && media["schema"] != nil {
			if mel.Schema, err = a.servedSchema(media["schema"]); err != nil {
				return nil, fmt.Errorf("content.%s: %w", mt, err)
			}
		}
		if mt != picked {
			mel.Need += ", sent with Accept: " + mt
		}
		out = append(out, mel)
	}
	links := obj(resp["links"])
	for _, link := range slices.Sorted(maps.Keys(links)) {
		l, err := a.spec.deref(links[link])
		if err != nil {
			return nil, fmt.Errorf("links.%s: %w", link, err)
		}
		out = append(out, Element{
			Kind: KindLink, Op: s.name, Name: el.Name + " " + link, Pointer: el.Pointer + "/links/" + escape(link), File: s.file,
			Target: cmp.Or(str(l["operationId"]), str(l["operationRef"])), Status: el.Status,
		})
	}
	return out, nil
}

// bodyElements returns a function that lists an operation's request body, with one element for
// each media type.
func (a *analyzer) bodyElements(s opSite) func() ([]Element, error) {
	return func() ([]Element, error) {
		body, err := a.spec.deref(s.op["requestBody"])
		if err != nil {
			return nil, fmt.Errorf("requestBody: %w", err)
		}
		at := placed(s.op["requestBody"], s.at("requestBody"))
		var out []Element
		for _, mt := range slices.Sorted(maps.Keys(obj(body["content"]))) {
			out = append(out, Element{
				Kind: KindBody, Op: s.name, Name: mt, Pointer: at + "/content/" + escape(mt), File: s.file, MediaType: mt,
				Need: "a request whose body is " + mt + ", answered as the spec says",
			})
		}
		return out, nil
	}
}

// paramElements returns a function that lists an operation's parameters, including its
// path's.
func (a *analyzer) paramElements(s opSite) func() ([]Element, error) {
	return func() ([]Element, error) {
		params, err := a.parameterAt(s.e, s.method, s.op)
		if err != nil {
			return nil, err
		}
		checked := map[string]bool{}
		for _, c := range s.o.params {
			checked[c.in+" "+strings.ToLower(c.name)] = true
		}
		reads := map[string]bool{}
		if s.o.list != nil {
			reads = s.o.list.reads()
		}
		var out []Element
		for _, p := range params {
			in, name := str(p.prm["in"]), str(p.prm["name"])
			out = append(out, Element{
				Kind: KindParameter, Op: s.name, Name: in + " " + name, Pointer: p.ptr, File: s.file, In: in, Field: name,
				Need: paramNeed(in, name, reads[name], checked[in+" "+strings.ToLower(name)]),
			})
		}
		return out, nil
	}
}

// paramNeed returns what a request must do to show a parameter. The parameter is one that the
// list reads, one that the route checks, or one that has neither use.
func paramNeed(in, name string, read, checked bool) string {
	switch {
	case in == "path":
		return "a request to it"
	case in == "header" && ignoredHeaders[http.CanonicalHeaderKey(name)]:
		return "a request whose own " + http.CanonicalHeaderKey(name) + " header the route reads"
	case read:
		return "enough records that " + name + " changes the answer"
	case checked:
		return "a request whose " + in + " " + name + " breaks its schema, refused"
	}
	return "a request whose " + in + " " + name + " changes the answer"
}

// securityElements returns the security requirements that an operation declares, or the spec's
// requirements if the operation declares none. An empty requirement makes the others optional
// and shows nothing.
func (a *analyzer) securityElements(s opSite) []Element {
	security, declared := s.op["security"]
	if !declared {
		security = a.spec.root["security"]
	}
	var out []Element
	for i, raw := range asList(security) {
		req := obj(raw)
		if len(req) == 0 {
			continue
		}
		schemes := slices.Sorted(maps.Keys(req))
		el := Element{Kind: KindSecurity, Op: s.name, Name: strings.Join(schemes, "+"), File: s.file, Pointer: pointer("security", fmt.Sprint(i)),
			Need: "a request without " + strings.Join(schemes, " and ") + "'s credential, refused"}
		if declared {
			el.Pointer = s.at("security", fmt.Sprint(i))
		}
		if obj(s.op["responses"])["401"] != nil {
			el.Need += " 401"
		}
		out = append(out, el)
	}
	return out
}

// listElements returns what a list reads beyond its records: its paging, its sort and each
// filter. A request that sends one of the list's parameters shows each.
func listElements(s opSite) []Element {
	l := s.o.list
	if l == nil {
		return nil
	}
	size := ""
	if l.page != nil {
		size = l.page.size
	}
	el := func(name, need string, params ...string) Element {
		return Element{Kind: KindList, Op: s.name, Name: name, Pointer: s.at(), File: dataFile(l.model), Params: params, Need: need, Wrap: l.wrap, Size: size}
	}
	var out []Element
	if pg := l.page; pg != nil && pg.style != "" {
		params := slices.DeleteFunc([]string{pg.offset, pg.page, pg.after, pg.before, pg.token}, func(p string) bool { return p == "" })
		need := "more records of " + l.model.name + " than one page holds, and a request for the second (" + strings.Join(params, " or ") + ")"
		if len(params) == 0 {
			// A size alone (limit) names no second page. It pages only the first n records,
			// and a request that sends it shows that.
			params = []string{pg.size}
			need = "more records of " + l.model.name + " than " + pg.size + " asks for, and a request that sends it"
		}
		out = append(out, el("page", need, params...))
	}
	if l.sort != nil {
		out = append(out, el("sort "+l.sort.param, "records of "+l.model.name+" in an order "+l.sort.param+" changes, and a request that sends it", l.sort.param))
	}
	for _, f := range l.filters {
		out = append(out, el("filter "+f.name, "records of "+l.model.name+" some of which "+f.name+" leaves out, and a request that sends it", f.name))
	}
	return out
}

// responseNeed returns what a request must do to be answered with key, a declared status, by
// o.
func responseNeed(o *operation, key, description string) string {
	switch {
	case key == o.defaultKey:
		return "a request it answers " + key + " without Prefer: code="
	case key == "404" && (o.lookup != nil || o.write != nil):
		return "a request naming a record that is not there"
	case key == "409" && o.write != nil && o.method == "POST":
		return "a create naming a record that is there"
	case o.body != nil && key == o.body.invalid:
		return "a request whose body breaks its schema"
	case description != "":
		return "a request it answers " + key + " without Prefer: code=; the spec says: " + oneLine(description)
	}
	return "a request it answers " + key + " without Prefer: code="
}

// modelElements returns the elements of each model with records. The variations are each enum
// value, each alternative and discriminator value, a nullable field as null and an optional
// field left out. The relations are the fields that name another model's record.
func (a *analyzer) modelElements() ([]Element, error) {
	var out []Element
	for _, name := range slices.Sorted(maps.Keys(a.records.byModel)) {
		m := a.models[name]
		s, _ := a.spec.deref(m.schema)
		alts, err := a.alternatives(m, s)
		if err != nil {
			return nil, err
		}
		for _, el := range append(append(choiceElements(m), alts...), a.fieldElements(m, s)...) {
			el.Kind, el.Op, el.File = KindVariation, name, dataFile(m)
			el.Pointer = cmp.Or(el.Pointer, pointer("components", "schemas", name))
			out = append(out, el)
		}
		for _, field := range slices.Sorted(maps.Keys(a.records.refs[name])) {
			ref := a.records.refs[name][field]
			out = append(out, Element{
				Kind: KindRelation, Op: name, Name: field, Pointer: pointer("components", "schemas", name), File: dataFile(m), Field: field,
				Need: "a record of " + name + " whose " + field + " names a record of " + ref.model + " by its " + ref.field + ", that record first",
			})
		}
	}
	return out, nil
}

// choiceElements returns one element for each value of m's discriminator. A record with that
// value shows it.
func choiceElements(m *model) []Element {
	var out []Element
	for _, c := range m.choices {
		out = append(out, Element{Name: m.choose + "=" + c.is, Field: m.choose, Value: c.is, Need: "a record of " + m.name + " whose " + m.choose + " is " + c.is})
	}
	return out
}

// alternatives returns an element for each oneOf and anyOf alternative of s, which is m's
// schema, if no discriminator tells them apart. A record that its alternative's schema accepts
// shows each.
func (a *analyzer) alternatives(m *model, s map[string]any) ([]Element, error) {
	if len(m.choices) > 0 {
		return nil, nil
	}
	var out []Element
	for _, kw := range []string{"oneOf", "anyOf"} {
		for i, alt := range asList(s[kw]) {
			doc, err := a.servedSchema(alt)
			if err != nil {
				return nil, fmt.Errorf("%s.%s[%d]: %w", m.name, kw, i, err)
			}
			label := fmt.Sprintf("alternative %d", i+1)
			if ref := str(obj(alt)["$ref"]); ref != "" {
				label = ref[strings.LastIndex(ref, "/")+1:]
			}
			out = append(out, Element{Name: label, Pointer: pointer("components", "schemas", m.name, kw, fmt.Sprint(i)), Schema: doc, Need: "a record of " + m.name + " that is its " + label})
		}
	}
	return out, nil
}

// fieldElements returns elements for each field of m that a response shows: each value of its
// enum, null if the field may be null, and leaving it out if the field is optional. A record
// that needs a key, or a field that names another record, never leaves it out. So leaving it
// out is not a variation to show.
func (a *analyzer) fieldElements(m *model, s map[string]any) []Element {
	kept := map[string]bool{}
	for _, f := range append(slices.Clone(a.records.keys[m.name]), slices.Collect(maps.Keys(a.records.refs[m.name]))...) {
		kept[f] = true
	}
	for _, r := range asList(s["required"]) {
		kept[str(r)] = true
	}
	var out []Element
	for _, field := range slices.Sorted(maps.Keys(m.props)) {
		if slices.Contains(m.writeOnly, field) {
			continue
		}
		fs, _ := a.spec.deref(m.props[field])
		ptr := ""
		if obj(s["properties"])[field] != nil {
			ptr = pointer("components", "schemas", m.name, "properties", field)
		}
		whose := "a record of " + m.name + " whose " + field + " is "
		for _, v := range asList(fs["enum"]) {
			out = append(out, Element{Name: field + "=" + fmt.Sprint(v), Pointer: ptr, Field: field, Value: v, Need: whose + fmt.Sprint(v)})
		}
		if nullable(fs) {
			out = append(out, Element{Name: field + "=null", Pointer: ptr, Field: field, Need: whose + "null"})
		}
		if !kept[field] && !slices.Contains(m.readOnly, field) {
			out = append(out, Element{Name: field + " left out", Pointer: ptr, Field: field, Absent: true, Need: "a record of " + m.name + " without " + field})
		}
	}
	return out
}

func dataFile(m *model) string { return "data/" + m.stem + ".json" }

// placedParam is a parameter with the pointer to where the spec declares it.
type placedParam struct {
	prm map[string]any
	ptr string
}

// parameterAt returns the parameters of method's operation on e's path, as analyzer.parameters
// reads them, each with its pointer. The operation's own parameters come first.
func (a *analyzer) parameterAt(e pathEntry, method string, op map[string]any) ([]placedParam, error) {
	var out []placedParam
	seen := map[string]bool{}
	for _, src := range []struct {
		list []any
		ptr  func(i int) string
	}{
		{asList(op["parameters"]), func(i int) string { return opPointer(e.path, method, "parameters", fmt.Sprint(i)) }},
		{asList(e.item["parameters"]), func(i int) string { return pointer("paths", e.path, "parameters", fmt.Sprint(i)) }},
	} {
		for i, raw := range src.list {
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
				out = append(out, placedParam{prm, src.ptr(i)})
			}
		}
	}
	return out, nil
}

// placed returns where the spec declares raw. That is the component that a local $ref names,
// or else ptr, where raw sits.
func placed(raw any, ptr string) string {
	if ref := str(obj(raw)["$ref"]); strings.HasPrefix(ref, "#/") {
		return ref
	}
	return ptr
}

// escape returns key as one key of a JSON pointer.
func escape(key string) string { return strings.TrimPrefix(pointer(key), "#/") }
