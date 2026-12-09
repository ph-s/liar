package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// A mark is a `// TODO(liar): <what to write>` line above a place that the spec leaves to the
// author. The text of each mark is decided here and held on the plan. emit writes it where it
// sits, and the report's Todos are read from the same values, so a mark and its report line
// cannot say different things.

// steps are the two places where a stateful write's own logic goes, named compute and refuse
// in its handler, and what the marks above them say. compute sets the fields that the record
// stores. refuse returns a declared status that turns the request down, before the write.
type steps struct {
	compute     bool     // a remove stores no record, so has no compute
	computeMark string   // the mark above compute, naming the fields it is to set; "" for none
	refuse      []string // one mark for each status that the write declares and never chooses itself
	// checked is the schema that a body is held to before a step runs, as the comment over the
	// steps names it. invalid is the status that answers a body that breaks the schema. Both
	// are "" if no schema holds every body that the steps see.
	checked, invalid string
}

// refusable holds the statuses that refuse is marked for when a write declares one and never
// chooses it. A request's content, or the records that it names, decide these statuses.
// Credentials, rates and transport (401, 403, 429, 413) are not a route's own logic, and would
// mark nearly every write.
var refusable = []int{400, 404, 409, 410, 412, 422, 423, 424, 428}

// stepsOf returns a stateful write's steps, with the marks above them. rs are the responses
// that the operation declares.
func (o *operation) stepsOf(rs opResponses) *steps {
	st := &steps{compute: o.write.kind != writeRemove}
	// A body that may be a JSON Patch is checked by applying it, and a body that is not JSON
	// is not checked at all. So neither kind is a body that the schema has accepted.
	if b := o.body; b != nil && !b.jsonPatch && !b.nonJSON {
		st.checked, st.invalid = cmp.Or(b.name, "its schema"), b.invalid
	}
	if set := andList(o.write.notComputed()); o.write.kind == writeCreate && set != "" {
		st.computeMark = "set " + set + " here."
	}
	chosen := o.chosen()
	for _, r := range rs.list {
		if slices.Contains(refusable, r.status) && r.key == strconv.Itoa(r.status) && !chosen[r.key] {
			st.refuse = append(st.refuse, refuseMark(r.key, str(r.resp["description"])))
		}
	}
	return st
}

// chosen returns the statuses that an operation's route answers by itself: its default, the
// statuses that answer a parameter or a body that breaks its schema, and the statuses that its
// write answers.
func (o *operation) chosen() map[string]bool {
	out := map[string]bool{o.defaultKey: true}
	for _, c := range o.params {
		out[c.invalid] = true
	}
	if o.body != nil {
		out[o.body.invalid] = true
	}
	if o.write != nil {
		for _, s := range o.write.answered() {
			out[s] = true
		}
	}
	return out
}

// refuseMark returns what the mark of refuse says for a status that the write declares: when
// the spec's description of the status holds, return it. The condition comes first, as in
// every instruction liar writes, so that the reader knows when before what. A
// description that reads as a clause is the condition. A name (Conflict) is quoted beside the
// status. A long description, or none, is left to the spec.
func refuseMark(key, description string) string {
	s := oneLine(description)
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	words := len(strings.Fields(s))
	switch {
	case s == "" || len(s) > 120:
		return fmt.Sprintf("when the request should get '%s', return it.", key)
	case words < 3:
		return fmt.Sprintf("when the request should get '%s' (%s), return it.", key, s)
	}
	if r := []rune(s); len(r) > 1 && unicode.IsUpper(r[0]) && unicode.IsLower(r[1]) {
		s = string(unicode.ToLower(r[0])) + string(r[1:])
	}
	return fmt.Sprintf("when %s, return '%s'.", s, key)
}

// statelessMark is the mark on a write that keeps nothing, where a test may read back what the
// request wrote. The report's stateless line for the write says why.
const statelessMark = "if a later request reads what this request changes, keep the change in the store here."

// optedOut reports whether the spec itself keeps an operation on e stateless, with
// x-liar-resource: false on its path or on the schema of its body. Such a write is not marked,
// because the author chose that it keeps nothing.
func (a *analyzer) optedOut(e pathEntry, body *model) bool {
	return e.item["x-liar-resource"] == false || body != nil && obj(a.resolved(body.schema))["x-liar-resource"] == false
}

// undone returns the marks for what an operation's query parameters ask of it and it does not
// do. These are a sort that liar does not apply to a list, and every parameter that no list
// reads. On an operation that is not a list, that is every parameter. sent are the parameters
// that a callback's URL reads, which the operation does use.
func (a *analyzer) undone(e pathEntry, op map[string]any, list *opPlan, sent map[string]bool) ([]string, error) {
	params, err := a.parameters(e.item, op)
	if err != nil {
		return nil, err
	}
	read := maps.Clone(sent)
	var out []string
	if list != nil {
		maps.Copy(read, list.reads())
		if list.unsorted != "" {
			read[list.unsorted] = true
			out = append(out, "order the rows by "+list.unsorted+" here.")
		}
	}
	var unused, carried []string
	for _, prm := range params {
		name, in := str(prm["name"]), str(prm["in"])
		switch {
		case in == "query" && !read[name]:
			unused = append(unused, name)
		case in == "header" && !ignoredHeaders[http.CanonicalHeaderKey(name)] && !read["header "+http.CanonicalHeaderKey(name)], in == "cookie":
			// A header or a cookie is checked where it is required, and nothing reads it.
			// What it changes in the answer is the author's to write, as an unread query
			// parameter's is.
			carried = append(carried, "the "+name+" "+in)
		}
	}
	if len(unused) > 0 {
		out = append(out, "use "+andList(unused)+" in this answer.")
	}
	if len(carried) > 0 {
		out = append(out, "use "+andList(carried)+" in this answer.")
	}
	if mts := otherMedia(a.spec, op); len(mts) > 0 {
		out = append(out, "when Accept asks for "+orList(mts)+", answer with that type.")
	}
	return out, nil
}

// otherMedia returns the media types that op's responses declare besides the one that each
// response answers with. A request's Accept may ask for them, and the mock does not answer
// them.
func otherMedia(spec *Spec, op map[string]any) []string {
	seen := map[string]bool{}
	for _, raw := range obj(op["responses"]) {
		resp, _ := spec.deref(raw)
		content := obj(resp["content"])
		picked, _, _ := pickMedia(content)
		for mt := range content {
			if mt != picked {
				seen[mt] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// orList returns names as a sentence offers a choice of them: a, b or c.
func orList(names []string) string {
	if len(names) < 2 {
		return andList(names)
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// mark decides the marks at the places that every import has, where the records a test needs
// go. One place is above a stateful resource's data/ file in the router's store::. The other
// is above a model's data/ file in the first route file that reads its records. It then
// gathers every mark into the report.
func (p *Plan) mark() {
	seen := map[*model]bool{}
	for _, rf := range p.routes {
		rf.recordMarks = map[*model]string{}
		for _, m := range rf.records {
			if !seen[m] {
				rf.recordMarks[m] = "add the records a test needs to data/" + m.stem + ".json."
			}
			seen[m] = true
		}
	}
	for _, sp := range p.stores {
		sp.mark = "add the records a test needs to data/" + sp.model.stem + ".json."
		if sp.singleton != "" {
			sp.mark = "put the record a test needs in data/" + sp.model.stem + ".json."
		}
	}
	p.report.Todos = p.todos()
}

// todos returns the marks that the plan holds, file by file in the order that the report lists
// them. The order is each route file's marks (its data/ files, then operation by operation),
// the router's, each webhook helper's and each authorize scheme's.
func (p *Plan) todos() []Todo {
	var out []Todo
	for _, rf := range p.routes {
		file := "routes/" + rf.name + ".jsonnet"
		for _, m := range rf.records {
			if t := rf.recordMarks[m]; t != "" {
				out = append(out, Todo{File: file, Text: t})
			}
		}
		for _, pattern := range rf.paths {
			for _, o := range rf.ops[pattern] {
				out = append(out, operationTodos(file, o)...)
			}
		}
	}
	for _, sp := range p.stores {
		out = append(out, Todo{File: "liar.jsonnet", Text: sp.mark})
	}
	if p.webhooks != nil {
		for _, h := range p.webhooks.helpers {
			out = append(out, Todo{File: "lib/webhooks.libsonnet", Text: h.mark})
		}
	}
	if p.authorize != nil {
		for _, s := range p.authorize.schemes {
			out = append(out, Todo{File: "lib/authorize.libsonnet", Text: s.mark})
		}
	}
	return out
}

// operationTodos returns o's marks in file: its own, then the marks of its stateful write's
// compute and refuse steps.
func operationTodos(file string, o *operation) []Todo {
	texts := slices.Clone(o.todos)
	if st := o.steps; st != nil {
		if st.computeMark != "" {
			texts = append(texts, st.computeMark)
		}
		texts = append(texts, st.refuse...)
	}
	out := make([]Todo, len(texts))
	for i, t := range texts {
		out[i] = Todo{File: file, Op: o.method + " " + o.path, Text: t}
	}
	return out
}

// andList returns names as a sentence lists them: a, b and c.
func andList(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
