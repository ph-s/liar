package openapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
	"github.com/ph-s/liar/internal/server"
	"github.com/ph-s/liar/internal/validate"
)

// served is a spec that was imported into a folder and served in-process. It holds what the
// walk and the never-worse comparison need to read of the spec. That is the plan that the
// import made, and an analyzer of the spec that holds each response to what the spec declares.
type served struct {
	spec    *Spec
	plan    *Plan
	a       *analyzer
	dir     string
	srv     *server.Server
	log     *bytes.Buffer
	ops     map[string]*operation // "METHOD pattern"
	samples int
	router  string
	// warnings are what liar check said of the mock. They include each data/ record whose
	// value its schema refuses, as the example of the spec gave the value.
	warnings []string
}

// restart serves the same files from a fresh server. The store goes back to the records in
// data/.
func (s *served) restart() error {
	s.srv = server.New(server.Options{Eval: eval.Options{RouterPath: s.router}, Log: server.LogVerbose, ErrOut: s.log, VMs: 2})
	return s.srv.LoadError()
}

// edit changes one file of an import before it is served, as an author would. change gets the
// file as import wrote it, or "" if import did not write the file. It returns what to serve.
type edit struct {
	path   string
	change func(string) string
}

// serveSpec imports spec with opts into dir, applies edits, and serves the result. problems
// are what liar check says of the mock. err is set if the mock could not be written or loaded,
// or if an edit changed nothing.
func serveSpec(spec *Spec, opts Options, dir string, edits ...edit) (s *served, problems []string, err error) {
	return serveSpecAt(spec, opts, dir, eval.Clock{}, edits...)
}

// serveSpecAt is serveSpec with the clock of the mock set to clock.
func serveSpecAt(spec *Spec, opts Options, dir string, clock eval.Clock, edits ...edit) (s *served, problems []string, err error) {
	opts.Source = "openapi.yaml"
	res, err := Generate(spec, opts)
	if err != nil {
		return nil, nil, fmt.Errorf("import: %w", err)
	}
	for _, e := range edits {
		was := string(res.Files[e.path])
		now := e.change(was)
		if now == was {
			return nil, nil, fmt.Errorf("the edit of %s changes nothing", e.path)
		}
		res.Files[e.path] = []byte(now)
	}
	for path, b := range res.Files {
		target := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return nil, nil, err
		}
	}
	plan, _, err := analyze(spec, opts)
	if err != nil {
		return nil, nil, err
	}
	router := filepath.Join(dir, "liar.jsonnet")
	vm, err := loader.NewVM(eval.Options{RouterPath: router, Clock: clock})
	if err != nil {
		return nil, nil, err
	}
	table, err := loader.RouteTable(vm, 30*time.Second)
	if err != nil {
		return nil, nil, fmt.Errorf("the router does not load: %w", err)
	}
	problems = append(problems, table.Warnings()...)
	a := newAnalyzer(spec)
	if err := a.addModels(); err != nil {
		return nil, nil, err
	}
	a.planModels()
	log := &bytes.Buffer{}
	srv := server.New(server.Options{Eval: eval.Options{RouterPath: router, Clock: clock}, Log: server.LogVerbose, ErrOut: log, VMs: 2})
	if err := srv.LoadError(); err != nil {
		return nil, nil, err
	}
	s = &served{spec: spec, plan: plan, a: a, dir: dir, srv: srv, log: log, ops: map[string]*operation{}, router: router, warnings: problems}
	for _, rf := range plan.routes {
		for pattern, ops := range rf.ops {
			for _, o := range ops {
				s.ops[o.method+" "+pattern] = o
			}
		}
	}
	return s, problems, nil
}

// answer is one response that the mock gave.
type answer struct {
	status int
	header http.Header
	body   []byte
}

func (ans answer) json() any {
	var v any
	if json.Unmarshal(ans.body, &v) != nil {
		return nil
	}
	return v
}

// do sends one request to the mock. target is a path below the base of the spec, with its
// query.
func (s *served) do(method, target string, body any, headers map[string]string) answer {
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, s.plan.base+target, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, s.plan.base+target, nil)
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Host") {
			r.Host = v // net/http moves Host out of the header map
			continue
		}
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.srv.ServeHTTP(w, r)
	return answer{status: w.Code, header: w.Header(), body: w.Body.Bytes()}
}

// sample returns a value of schema, drawn as liar import draws one, for a request body. It
// uses the values of the drawer itself. It evaluates them in the folder of the mock, so the
// new() of each model is the one that the import wrote.
func (s *served) sample(schema any) (any, error) {
	s.samples++
	d := drawer{a: s.a}
	sd := seed{root: strconv.Itoa(1000 + s.samples)}
	v, _ := d.value(schema, sd, "", 0)
	// The new() of a model leaves its writeOnly fields out, because no response shows one. A
	// request sends them.
	if m := s.a.modelOf(schema); m != nil && m.objectish && len(m.writeOnly) > 0 {
		var fields []objectField
		for i, f := range m.writeOnly {
			fv, _ := d.value(m.props[f], sd.derive(100+i), f, 0)
			fields = append(fields, objectField{f, fv})
		}
		v = sumValue{[]value{v, objectValue{fields}}}
	}
	u := newUses()
	u.add(v)
	src := emitLocals(u, nil, "model/") + "\n" + expr(v) + "\n"
	path := filepath.Join(s.dir, "_sample.jsonnet")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		return nil, err
	}
	vm, err := eval.New(eval.Options{RouterPath: path})
	if err != nil {
		return nil, err
	}
	raw, err := vm.EvaluateWith(context.Background(), nil)
	if err != nil {
		return nil, fmt.Errorf("drawing a request body: %w", err)
	}
	var out any
	return out, json.Unmarshal(raw, &out)
}

// specOp returns the operation that the spec declares at path for method.
func (s *served) specOp(path, method string) map[string]any {
	item, _ := s.spec.deref(obj(s.spec.root["paths"])[path])
	return obj(item[strings.ToLower(method)])
}

// declaredResponse returns the response that the spec declares for status, by its code, its
// range or default. It returns nil if there is none.
func (s *served) declaredResponse(op map[string]any, status int) map[string]any {
	responses := obj(op["responses"])
	code := strconv.Itoa(status)
	for _, k := range []string{code, code[:1] + "XX", code[:1] + "xx", "default"} {
		if r, ok := responses[k]; ok {
			resp, _ := s.spec.deref(r)
			if resp == nil {
				resp = map[string]any{}
			}
			return resp
		}
	}
	return nil
}

// check holds a response to the spec. The status must be declared, and a JSON body must hold
// the declared schema. writeOnly fields are excused, because the mock never shows one. check
// returns "" if the response meets both rules.
func (s *served) check(path, method string, ans answer) string {
	p, _ := s.checked(path, method, ans)
	return p
}

// checked is check, and it also returns the violations of the body if the body breaks its
// schema.
func (s *served) checked(path, method string, ans answer) (string, []string) {
	op := s.specOp(path, method)
	resp := s.declaredResponse(op, ans.status)
	if resp == nil {
		return fmt.Sprintf("%s %s answered %d, which it does not declare: %s", method, path, ans.status, short(ans.body)), nil
	}
	_, media, isJSON := pickMedia(obj(resp["content"]))
	if !isJSON || media["schema"] == nil || len(ans.body) == 0 {
		return "", nil
	}
	var body any
	if err := json.Unmarshal(ans.body, &body); err != nil {
		return fmt.Sprintf("%s %s answered %d with JSON that does not parse: %s", method, path, ans.status, short(ans.body)), nil
	}
	violations, err := s.violations(media["schema"], body)
	if err != nil {
		return fmt.Sprintf("%s %s: the declared schema does not compile: %v", method, path, err), nil
	}
	if len(violations) > 0 {
		return fmt.Sprintf("%s %s answered %d with a body its schema refuses: %s; body %s", method, path, ans.status, strings.Join(violations, "; "), short(ans.body)), violations
	}
	return "", nil
}

// seeded reports whether liar check already reported every violation for a data/ record, with
// the same field refused for the same reason. A stateful write answers with the record that it
// keeps. So if the spec's own example gave a seed a value that its schema refuses, the answer
// shows that value. A stateless write answered another example.
func (s *served) seeded(violations []string) bool {
	if len(violations) == 0 {
		return false
	}
	for _, v := range violations {
		path, msg, ok := strings.Cut(v, ": ")
		leaf := path[max(strings.LastIndexAny(path, ".]"), 0)+1:]
		if !ok || !slices.ContainsFunc(s.warnings, func(w string) bool {
			return strings.HasPrefix(w, "data/") && strings.HasSuffix(w, "."+leaf+": "+msg)
		}) {
			return false
		}
	}
	return true
}

func short(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "…"
	}
	return string(b)
}

// violations returns what schema, a schema of the spec, says is wrong with v.
func (s *served) violations(schema any, v any) ([]string, error) {
	doc, err := s.a.servedSchema(schema)
	if err != nil {
		return nil, err
	}
	sch, err := validate.CompileValue(doc)
	if err != nil {
		return nil, err
	}
	return sch.Violations(v), nil
}

// request is what the comparison and the walk send for an operation. It has the target, with
// every path parameter filled from the seed records. It has the required query and header
// parameters. It has a body drawn from the schema.
type request struct {
	target  string
	body    any
	headers map[string]string
}

func (s *served) request(e pathEntry, op map[string]any, pathVals map[string]string) (request, error) {
	req := request{headers: map[string]string{}}
	params, err := s.a.parameters(e.item, op)
	if err != nil {
		return req, err
	}
	target := e.pattern
	query := url.Values{}
	for _, prm := range params {
		name := str(prm["name"])
		switch str(prm["in"]) {
		case "path":
			v, ok := pathVals[paramName(name)]
			if !ok {
				v = s.paramValue(e, paramName(name), prm)
			}
			target = strings.Replace(target, "{"+paramName(name)+"}", url.PathEscape(v), 1)
		case "query":
			if prm["required"] == true {
				query.Set(name, s.scalar(prm))
			}
		case "header":
			if prm["required"] == true {
				req.headers[name] = s.scalar(prm)
			}
		}
	}
	for strings.Contains(target, "{") {
		i, j := strings.Index(target, "{"), strings.Index(target, "}")
		name := target[i+1 : j]
		v, ok := pathVals[name]
		if !ok {
			v = s.paramValue(e, name, nil)
		}
		target = target[:i] + url.PathEscape(v) + target[j+1:]
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req.target = target
	if rb, _ := s.spec.deref(op["requestBody"]); rb != nil {
		content := obj(rb["content"])
		mt, media, isJSON := pickMedia(content)
		// This picks the media type that the import checks a body against. It is a JSON type
		// other than a JSON Patch, if the operation takes one.
		for _, k := range slices.Sorted(maps.Keys(content)) {
			if isPatchMedia(mt) && isJSONMedia(k) && !isPatchMedia(k) {
				mt, media = k, obj(content[k])
			}
		}
		if isJSON && media["schema"] != nil {
			if req.body, err = s.sample(media["schema"]); err != nil {
				return req, err
			}
		}
	}
	return req, nil
}

// paramValue returns a value for a path parameter. It returns the key of a seed record if a
// lookup at this path reads one. Otherwise it returns the example of the parameter itself, and
// if there is none, 1.
func (s *served) paramValue(e pathEntry, name string, prm map[string]any) string {
	for _, f := range s.familiesAt(e.pattern) {
		rec := s.seed(f.store.model)
		if f.param == name && rec != nil {
			return asText(rec[f.store.key])
		}
		for _, p := range f.parents {
			if p.param == name && rec != nil && rec[p.field] != nil {
				return asText(rec[p.field])
			}
		}
	}
	for _, rs := range s.plan.data {
		if o := s.ops["GET "+e.pattern]; o != nil && o.lookup != nil && o.lookup.param == name && o.lookup.model == rs.model && len(rs.records) > 0 {
			return asText(obj(rs.records[0])[o.lookup.field])
		}
	}
	if prm != nil {
		return s.scalar(prm)
	}
	return "1"
}

// familiesAt returns the stateful families whose collection or item path pattern is pattern,
// or whose item pattern is a prefix of pattern as a path.
func (s *served) familiesAt(pattern string) []*familyPlan {
	var out []*familyPlan
	for _, sp := range s.plan.stores {
		for _, f := range sp.families {
			if pattern == f.item || pattern == f.collection || strings.HasPrefix(pattern, f.item+"/") {
				out = append(out, f)
			}
		}
	}
	return out
}

// seed returns the first seed record of m, or nil.
func (s *served) seed(m *model) map[string]any {
	for _, rs := range s.plan.data {
		if rs.model == m && len(rs.records) > 0 {
			return obj(rs.records[0])
		}
	}
	return nil
}

// scalar returns a value for a query, header or path parameter, as the string that is sent.
func (s *served) scalar(prm map[string]any) string {
	if ex, ok := prm["example"]; ok {
		return headerString(ex)
	}
	sm := obj(s.a.resolved(prm["schema"]))
	if v, ok := given(sm); ok {
		return headerString(v)
	}
	if enum := asList(sm["enum"]); len(enum) > 0 {
		return headerString(enum[0])
	}
	switch schemaType(sm) {
	case "integer", "number":
		if n, ok := number(sm["minimum"]); ok {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
		return "1"
	case "boolean":
		return "true"
	case "array":
		return s.scalar(map[string]any{"schema": sm["items"]})
	}
	if pattern := str(sm["pattern"]); pattern != "" {
		lo, hi := lengths(sm)
		if v, ok := patternString(pattern, lo, hi); ok {
			return v
		}
	}
	if sm["format"] == "uuid" {
		return "00000000-0000-4000-8000-000000000001"
	}
	if sm["format"] == "date" {
		return "2025-01-01"
	}
	if sm["format"] == "date-time" {
		return "2025-01-01T00:00:00Z"
	}
	return "x"
}

// servedEntries returns the paths of the spec that liar serves, sorted, as analyze reads them.
func (s *served) servedEntries() []pathEntry {
	entries, _ := newAnalyzer(s.spec).pathEntries()
	var out []pathEntry
	for _, e := range entries {
		if e.why == "" {
			out = append(out, e)
		}
	}
	return out
}

// neverWorse sends every operation of the spec the same requests against the stateless import
// and the stateful one. It reports each operation that answered a declared response before and
// no longer does. It also reports each answer of the stateful import that breaks the spec.
// The reads go first. Then each write meets the records of its resource as data/ starts them.
// An earlier write changes a store only if it answers 2xx. Before a write to a store that an
// earlier write changed, the stateful mock is restarted. So what one write changed is not what
// another write meets. A restart reloads the whole mock, which takes seconds for a large one,
// so neverWorse restarts only then. The stateless mock writes nothing and is never restarted.
// notCompared lists the operations that no request could be made for, with the reason. seeded
// lists the answers that break the spec only where a data/ record already does (see seeded).
func neverWorse(stateless, stateful *served) (problems []string, compared int, notCompared, seeded []string) {
	type call struct {
		e      pathEntry
		method string
	}
	var reads, writes []call
	for _, e := range stateful.servedEntries() {
		for _, method := range methodOrder {
			if obj(e.item[method]) == nil || method == "head" || method == "options" || method == "trace" {
				continue
			}
			if method == "get" {
				reads = append(reads, call{e, method})
			} else {
				writes = append(writes, call{e, method})
			}
		}
	}
	changed := map[*storePlan]bool{}
	for _, c := range append(reads, writes...) {
		op := obj(c.e.item[c.method])
		method := strings.ToUpper(c.method)
		req, err := stateful.request(c.e, op, nil)
		if err != nil {
			notCompared = append(notCompared, fmt.Sprintf("%s %s: %v", method, c.e.path, err))
			continue
		}
		var store *storePlan
		if o := stateful.ops[method+" "+c.e.pattern]; o != nil && o.write != nil {
			store = o.write.store
		}
		if store != nil && changed[store] {
			if err := stateful.restart(); err != nil {
				return append(problems, err.Error()), compared, notCompared, seeded
			}
			clear(changed)
		}
		start := time.Now()
		before := stateless.do(method, req.target, req.body, req.headers)
		after := stateful.do(method, req.target, req.body, req.headers)
		if os.Getenv("CORPUS_TRACE") != "" {
			fmt.Fprintf(os.Stderr, "trace: %s %s %d %d %s\n", method, req.target, before.status, after.status, time.Since(start).Round(time.Millisecond))
		}
		compared++
		if store != nil && after.status >= 200 && after.status < 300 {
			changed[store] = true
		}
		wasDeclared := stateless.declaredResponse(op, before.status) != nil
		if wasDeclared && stateful.declaredResponse(op, after.status) == nil {
			problems = append(problems, fmt.Sprintf("worse: %s %s answered %d stateless, %d stateful, which it does not declare: %s", method, req.target, before.status, after.status, short(after.body)))
			continue
		}
		if p, violations := stateful.checked(c.e.path, method, after); p != "" && stateless.check(c.e.path, method, before) == "" {
			if stateful.seeded(violations) {
				seeded = append(seeded, p)
			} else {
				problems = append(problems, "worse: "+p)
			}
		}
	}
	return problems, compared, notCompared, seeded
}

// walkOutcome is the result of the CRUD walk of one stateful resource.
type walkOutcome struct {
	resource string
	steps    []string // each step that was taken, as METHOD path status
	answers  []string // each answer: its status, headers and body, as sent
	problems []string
}

// walk takes every stateful resource of s through create, read, list, update, read, delete
// and read. Each step must answer its declared success. The read after a delete must be a 404.
// Every response must hold the schema of the spec. walk leaves out a step if the resource has
// no operation for it.
func walk(s *served) []walkOutcome {
	var out []walkOutcome
	entries := s.servedEntries()
	entryAt := map[string]pathEntry{}
	for _, e := range entries {
		if _, ok := entryAt[e.pattern]; !ok {
			entryAt[e.pattern] = e
		}
	}
	for _, sp := range s.plan.stores {
		if sp.singleton != "" {
			out = append(out, s.walkSingleton(sp, entryAt[sp.singleton]))
			continue
		}
		f := sp.families[0]
		for _, cand := range sp.families {
			if s.ops["POST "+cand.collection] != nil && s.ops["POST "+cand.collection].write != nil {
				f = cand
				break
			}
		}
		out = append(out, s.walkFamily(sp, f, entryAt))
	}
	return out
}

func (s *served) walkFamily(sp *storePlan, f *familyPlan, entryAt map[string]pathEntry) walkOutcome {
	w := walkOutcome{resource: sp.name}
	seed := s.seed(sp.model)
	vals := map[string]string{}
	for _, p := range f.parents {
		if seed != nil && seed[p.field] != nil {
			vals[p.param] = asText(seed[p.field])
		}
	}
	step := func(method, pattern string, body any, want func(int) bool, what string) (answer, bool) {
		e := entryAt[pattern]
		op := obj(e.item[strings.ToLower(method)])
		req, err := s.request(e, op, vals)
		if err != nil {
			w.problems = append(w.problems, fmt.Sprintf("%s %s: %v", method, e.path, err))
			return answer{}, false
		}
		if body != nil {
			req.body = body
		}
		ans := s.do(method, req.target, req.body, req.headers)
		w.steps = append(w.steps, fmt.Sprintf("%s %s %d", method, req.target, ans.status))
		w.answers = append(w.answers, fmt.Sprintf("%d %v %s", ans.status, ans.header, ans.body))
		if !want(ans.status) {
			w.problems = append(w.problems, fmt.Sprintf("%s: %s %s answered %d: %s\n%s", what, method, req.target, ans.status, short(ans.body), lastLines(s.log.String(), 4)))
			return ans, false
		}
		// A record that does not exist gets a 404 whether or not the spec declares one. So the
		// read after a delete is held to its status alone.
		if p := s.check(e.path, method, ans); p != "" && what != "read after the delete" {
			w.problems = append(w.problems, what+": "+p)
		}
		return ans, true
	}
	ok2xx := func(n int) bool { return n >= 200 && n < 300 }
	key := ""
	if seed != nil {
		key = asText(seed[sp.key])
	}
	if o := s.ops["POST "+f.collection]; o != nil && o.write != nil && o.write.kind == writeCreate {
		// A create that answers 409 for a key that exists is sent a key that no record holds.
		var body any
		if o.write.conflict != "" {
			e := entryAt[f.collection]
			req, err := s.request(e, obj(e.item["post"]), vals)
			if err == nil {
				if rec := obj(fieldAt(req.body, o.write.wrap)); rec != nil {
					if _, ok := rec[sp.key].(string); ok {
						rec[sp.key] = "walked-1"
					} else if _, ok := rec[sp.key]; ok {
						rec[sp.key] = 990001.0
					}
				}
				body = req.body
			}
		}
		ans, ok := step("POST", f.collection, body, ok2xx, "create")
		if !ok {
			return w
		}
		created := s.keyOf(ans, sp)
		if created == "" {
			w.problems = append(w.problems, "create: the response names no key, in its body or a Location header")
			return w
		}
		key = created
	}
	if key == "" {
		w.problems = append(w.problems, "no record to walk: no create, and no seed record")
		return w
	}
	vals[f.param] = key
	read, ok := step("GET", f.item, nil, func(n int) bool { return n == 200 }, "read")
	if !ok {
		return w
	}
	var record map[string]any
	if o := s.ops["GET "+f.item]; o != nil && o.lookup != nil {
		record = obj(fieldAt(read.json(), o.lookup.wrap))
	}
	s.walkList(&w, sp, f, vals, key, record, entryAt)
	for _, k := range []writeKind{writeReplace, writeUpsert, writeMerge, writePatch} {
		for _, method := range []string{"PUT", "PATCH", "POST"} {
			o := s.ops[method+" "+f.item]
			if o == nil || o.write == nil || o.write.kind != k {
				continue
			}
			var body any
			if k == writePatch && !o.write.merge {
				typed := any(key)
				if sp.keyType == "integer" || sp.keyType == "number" {
					n, _ := strconv.ParseFloat(key, 64)
					typed = n
				}
				body = []any{map[string]any{"op": "test", "path": "/" + sp.key, "value": typed}}
			}
			if _, ok := step(method, f.item, body, ok2xx, "update"); !ok {
				return w
			}
			if _, ok := step("GET", f.item, nil, func(n int) bool { return n == 200 }, "read after the update"); !ok {
				return w
			}
			goto updated
		}
	}
updated:
	if o := s.ops["DELETE "+f.item]; o != nil && o.write != nil {
		if _, ok := step("DELETE", f.item, nil, ok2xx, "delete"); !ok {
			return w
		}
		step("GET", f.item, nil, func(n int) bool { return n == 404 }, "read after the delete")
	}
	return w
}

// walkList finds the record of key in a list of the resource. It uses the GET of the
// collection, or else any GET that lists the records.
func (s *served) walkList(w *walkOutcome, sp *storePlan, f *familyPlan, vals map[string]string, key string, record map[string]any, entryAt map[string]pathEntry) {
	pattern := ""
	if o := s.ops["GET "+f.collection]; o != nil && (o.rows != nil || o.lookup == nil) && s.listsOf(o) == sp {
		pattern = f.collection
	} else {
		for _, p := range slices.Sorted(maps.Keys(s.ops)) {
			if o := s.ops[p]; strings.HasPrefix(p, "GET ") && s.listsOf(o) == sp && !strings.Contains(p, "{") {
				pattern = strings.TrimPrefix(p, "GET ")
				break
			}
		}
	}
	if pattern == "" {
		return
	}
	e := entryAt[pattern]
	req, err := s.request(e, obj(e.item["get"]), vals)
	if err != nil {
		w.problems = append(w.problems, "list: "+err.Error())
		return
	}
	o := s.ops["GET "+pattern]
	// The list asks each filter that it requires for the value of the record itself, so the
	// list includes the record.
	if plan := s.planOf(o); plan != nil && record != nil {
		target, query, _ := strings.Cut(req.target, "?")
		q, _ := url.ParseQuery(query)
		for _, fl := range plan.filters {
			if v, ok := record[fl.name]; ok && q.Has(fl.name) {
				if l, isList := v.([]any); isList && len(l) > 0 {
					v = l[0]
					if m := obj(v); m != nil {
						v = m["name"]
					}
				}
				q.Set(fl.name, asText(v))
			}
		}
		req.target = target
		if len(q) > 0 {
			req.target += "?" + q.Encode()
		}
	}
	if o.page != nil && o.page.size != "" {
		sep := "?"
		if strings.Contains(req.target, "?") {
			sep = "&"
		}
		req.target += sep + url.QueryEscape(o.page.size) + "=100"
	}
	ans := s.do("GET", req.target, nil, req.headers)
	w.steps = append(w.steps, fmt.Sprintf("GET %s %d", req.target, ans.status))
	if ans.status != 200 {
		w.problems = append(w.problems, fmt.Sprintf("list: GET %s answered %d: %s", req.target, ans.status, short(ans.body)))
		return
	}
	if p := s.check(e.path, "GET", ans); p != "" {
		w.problems = append(w.problems, "list: "+p)
	}
	plan := s.planOf(o)
	rows := asList(fieldAt(ans.json(), plan.wrap))
	for _, r := range rows {
		if asText(obj(r)[sp.key]) == key {
			return
		}
	}
	w.problems = append(w.problems, fmt.Sprintf("list: GET %s does not list %s %s: %s", req.target, sp.key, key, short(ans.body)))
}

// listsOf returns the store that a GET lists, or nil.
func (s *served) listsOf(o *operation) *storePlan {
	if o == nil || o.method != "GET" || o.lookup != nil || o.stored == nil {
		return nil
	}
	if p := s.planOf(o); p != nil && p.list {
		return o.stored
	}
	return nil
}

// planOf returns the records plan of a GET operation.
func (s *served) planOf(o *operation) *opPlan {
	if o.list != nil {
		return o.list
	}
	return o.lookup
}

// keyOf returns the key that the response of a create names. That is the last segment of the
// Location header. Otherwise it is the key field of the body, at the top level or inside one
// member object of the body.
func (s *served) keyOf(ans answer, sp *storePlan) string {
	if loc := ans.header.Get("Location"); loc != "" {
		last := loc[strings.LastIndex(loc, "/")+1:]
		if v, err := url.PathUnescape(last); err == nil {
			return v
		}
	}
	body := ans.json()
	if v, ok := obj(body)[sp.key]; ok {
		return asText(v)
	}
	for _, v := range obj(body) {
		if inner, ok := obj(v)[sp.key]; ok {
			return asText(inner)
		}
	}
	return ""
}

func (s *served) walkSingleton(sp *storePlan, e pathEntry) walkOutcome {
	w := walkOutcome{resource: sp.name}
	for _, method := range []string{"GET", "PUT", "PATCH", "GET"} {
		op := obj(e.item[strings.ToLower(method)])
		if op == nil {
			continue
		}
		req, err := s.request(e, op, nil)
		if err != nil {
			w.problems = append(w.problems, err.Error())
			continue
		}
		if method == "PATCH" && s.ops["PATCH "+e.pattern] != nil && s.ops["PATCH "+e.pattern].write != nil && s.ops["PATCH "+e.pattern].write.kind == writePatch {
			req.body = []any{}
		}
		ans := s.do(method, req.target, req.body, req.headers)
		w.steps = append(w.steps, fmt.Sprintf("%s %s %d", method, req.target, ans.status))
		if ans.status < 200 || ans.status >= 300 {
			w.problems = append(w.problems, fmt.Sprintf("%s %s answered %d: %s", method, req.target, ans.status, short(ans.body)))
			continue
		}
		if p := s.check(e.path, method, ans); p != "" {
			w.problems = append(w.problems, p)
		}
	}
	return w
}

// asText returns a JSON value as text, as a path segment or query value sends it. A whole
// number has no exponent, as the store prints a key.
func asText(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
