package openapi

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Report describes which parts of a spec liar import made stateful. It lists each stateful
// resource. It lists each family of paths or singleton that looked like a resource but is not
// one, and why. It lists each operation that keeps nothing, and why. liar import prints Lines
// and writes them into the router's header.
type Report struct {
	// Off is true for liar import --stateless. Nothing was made stateful, and the report says
	// nothing else about state.
	Off       bool
	Resources []Resource    // sorted by name
	Misses    []Miss        // in path order
	Stateless []StatelessOp // in path order, then method order
	// Errors is the schema that liar's own answers to a client's mistake take. It is nil if
	// the errors of the spec share no schema. In that case they answer liar's own Problem Details.
	Errors *ErrorShape
	// Todos are the places in the files that carry a TODO(liar) mark for their author. They are
	// in file order.
	Todos []Todo
	// Unstreamed are the responses whose media type gives an itemSchema but that answer a body
	// instead of streaming. They are in path order, then method order. The report names them
	// whether or not the import is stateful.
	Unstreamed []UnstreamedOp
	// Callbacks say what became of each request that the callbacks of an operation describe. They
	// are in path order, then method order, then the order of the callbacks themselves. Webhooks
	// say the same for each operation of the spec's webhooks, sorted by name. The report names
	// both whether or not the import is stateful.
	Callbacks []CallbackOp
	Webhooks  []WebhookOp
}

// UnstreamedOp describes a response with an itemSchema that is not streamed, and says why.
type UnstreamedOp struct {
	Op        string // GET /parts
	Response  string // the response key: 200, 2XX as 200, or default
	MediaType string
	Why       string
}

// Todo is one mark: a comment in File that says what to write at the line below it. Op is the
// operation whose handler holds the mark. It is "" for a mark in a place that every import
// has, such as where a test's records go or the value of a model's field.
type Todo struct {
	File string
	Op   string
	Text string
}

// ErrorShape describes how the mock's onError:: answers liar's own 400, 404, 405 and 413.
type ErrorShape struct {
	Schema  string // the component schema that the errors of the spec share
	Message string // the property that holds liar's message; "" if the schema has none
}

func (e ErrorShape) String() string {
	if e.Message == "" {
		return "liar's own 400, 404, 405 and 413 answer as " + e.Schema + ", drawn from its schema; liar's message is left out, since " + e.Schema + " has no required string property to put it in"
	}
	return "liar's own 400, 404, 405 and 413 answer as " + e.Schema + ", with liar's message in " + e.Message
}

// Resource describes one stateful resource.
type Resource struct {
	Name  string // the store collection
	Model string
	Key   string // "" for a singleton
	// Minted says how a create that names no key gets one.
	Minted string
	Paths  []string // as the spec writes them
	Data   string   // the data/ file that the resource starts from
	Ops    []ResourceOp
	// Computed lists, for each create, the fields of its record that the mock fills in and does
	// not compute. The spec leaves these to the logic of the server.
	Computed []Computed
}

// Computed lists the fields of the record that a create stores and fills from a const, a
// default, an example or a draw. A client cannot learn the real value of these fields.
type Computed struct {
	Op     string   // POST /orders
	Fields []string // lines[].unit_price_cents, status: sorted
}

// ResourceOp is one operation on a stateful resource, and what it does with the records.
type ResourceOp struct {
	Op   string // POST /pets
	Role string // lists, reads, creates, replaces, merges, applies a JSON Patch, removes
}

// Miss is a family of paths, or a singleton, that looked like a resource but is not one.
type Miss struct {
	Paths     []string
	Model     string // the model that its item GET answers, or ""
	Singleton bool
	Why       string
}

// StatelessOp is an operation that no stateful resource covers.
type StatelessOp struct {
	Op  string
	Why string
}

// Lines returns the report as liar import prints it. It has a line for each stateful
// resource, then a line for each operation left stateless, then the shape of liar's own errors.
func (r Report) Lines() []string {
	out := r.lines()
	if n := len(r.Todos); n > 0 {
		out = append(out, fmt.Sprintf("%d TODO(liar) %s; to list %s, run grep -rn 'TODO(liar)' .", n, plural(n, "mark", "marks"), plural(n, "it", "them")))
	}
	return out
}

// lines returns the report as the router's header holds it. That is Lines without the count of
// the marks, because the count would be a mark of its own for grep to find.
func (r Report) lines() []string {
	var out []string
	if r.Off {
		out = append(out, "stateful import is off (--stateless): no operation keeps what a client writes")
	} else {
		for _, res := range r.Resources {
			out = append(out, res.String())
		}
		for _, s := range r.Stateless {
			out = append(out, "stateless "+s.Op+": "+s.Why)
		}
		for _, t := range r.Todos {
			if t.Op != "" {
				out = append(out, "to do on "+t.Op+": "+t.Text)
			}
		}
	}
	for _, u := range r.Unstreamed {
		out = append(out, fmt.Sprintf("unstreamed %s %s (%s): %s, so it answers a body as if there were no itemSchema", u.Op, u.Response, u.MediaType, u.Why))
	}
	for _, c := range r.Callbacks {
		out = append(out, c.String())
	}
	for _, w := range r.Webhooks {
		out = append(out, w.String())
	}
	if r.Errors != nil {
		out = append(out, r.Errors.String())
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (r Resource) String() string {
	ops := make([]string, len(r.Ops))
	for i, o := range r.Ops {
		ops[i] = o.Op + " " + o.Role
	}
	how := "one record"
	switch {
	case r.Key != "" && r.Minted != "":
		how = fmt.Sprintf("keyed by %s (%s)", r.Key, r.Minted)
	case r.Key != "":
		how = "keyed by " + r.Key
	}
	for _, c := range r.Computed {
		ops = append(ops, "on "+c.Op+" the mock does not compute "+strings.Join(c.Fields, ", "))
	}
	return fmt.Sprintf("stateful %s at %s, %s, from %s: %s", r.Name, strings.Join(r.Paths, " and "), how, r.Data, strings.Join(ops, "; "))
}

// report gathers what planResources decided into a Report. Call it after the routes are
// planned.
func (a *analyzer) report(entries []pathEntry) Report {
	rep := Report{Misses: a.stateful.misses}
	for _, s := range a.stateful.stateless {
		if note := a.locations[s.Op]; note != "" {
			s.Why += "; " + note
		}
		rep.Stateless = append(rep.Stateless, s)
	}
	for _, name := range slices.Sorted(maps.Keys(a.stateful.stores)) {
		rep.Resources = append(rep.Resources, a.resource(a.stateful.stores[name], entries))
	}
	return rep
}

// resource returns the report's entry for the stateful resource sp. It holds the paths that
// serve the resource, and what each operation on them does with its records.
func (a *analyzer) resource(sp *storePlan, entries []pathEntry) Resource {
	res := Resource{Name: sp.name, Model: sp.model.name, Key: sp.key, Data: "data/" + sp.model.stem + ".json"}
	if a.creates(sp) {
		res.Minted = sp.minted()
	}
	patterns := map[string]bool{sp.singleton: sp.singleton != ""}
	for _, f := range sp.families {
		patterns[f.collection] = true
		patterns[f.item] = true
	}
	for _, e := range entries {
		if e.why != "" {
			continue
		}
		if patterns[e.pattern] && !slices.Contains(res.Paths, e.path) {
			res.Paths = append(res.Paths, e.path)
		}
		ops, computed := a.resourceOps(sp, e)
		res.Ops = append(res.Ops, ops...)
		res.Computed = append(res.Computed, computed...)
	}
	return res
}

// resourceOps returns what each operation at e does with the records of sp, if it reads or
// writes them. It also returns the fields that each create among them fills in and does not
// compute.
func (a *analyzer) resourceOps(sp *storePlan, e pathEntry) ([]ResourceOp, []Computed) {
	var ops []ResourceOp
	var computed []Computed
	for _, method := range e.methods {
		op := sentAs(method) + " " + e.path
		if w := a.stateful.writes[sentAs(method)+" "+e.pattern]; w != nil && w.store == sp {
			ops = append(ops, ResourceOp{Op: op, Role: w.describe()})
			if fields := w.notComputed(); len(fields) > 0 {
				computed = append(computed, Computed{Op: op, Fields: fields})
			}
			continue
		}
		if role := a.readRole(method, e); role != "" && a.storeRead(method, e) == sp {
			ops = append(ops, ResourceOp{Op: op, Role: role + a.listing(e)})
		}
	}
	return ops, computed
}

// creates reports whether some write creates records of sp.
func (a *analyzer) creates(sp *storePlan) bool {
	for _, w := range a.stateful.writes {
		if w.store == sp && w.kind == writeCreate {
			return true
		}
	}
	return false
}

// listing returns how the report says that the list a GET at e answers is paged and sorted.
// The text is " (...)", to follow the role. It returns "" if the answer is not a list, or
// if the list is neither paged nor sorted.
func (a *analyzer) listing(e pathEntry) string {
	plan := a.records.plans["get "+e.path]
	if plan == nil || !plan.list {
		return ""
	}
	var how []string
	if d := plan.page.describe(); d != "" {
		how = append(how, d)
	}
	if plan.sort != nil {
		how = append(how, plan.sort.describe())
	}
	if len(how) == 0 {
		return ""
	}
	return " (" + strings.Join(how, "; ") + ")"
}

// describe returns how the report says that a list is sorted. A spec rarely gives the order
// of a tie, so the order is liar's choice, and the text says so.
func (s *sortPlan) describe() string {
	out := "sorts by " + s.param
	if s.dflt != "" {
		out += ", " + s.dflt + " when none is asked for"
	}
	if s.key != "" {
		out += ", ties in ascending " + s.key + ", liar's choice"
	}
	return out
}

// storeRead returns the stateful resource that a GET reads, or nil.
func (a *analyzer) storeRead(method string, e pathEntry) *storePlan {
	if sp := a.stateful.singletons[e.pattern]; sp != nil && method == "get" {
		return sp
	}
	if plan := a.records.plans["get "+e.path]; plan != nil && method == "get" {
		return a.stateful.stores[plan.model.name]
	}
	return nil
}

// minted returns how the report says that a create that names no key gets one.
func (sp *storePlan) minted() string {
	switch sp.keyType {
	case "integer", "number":
		return "a create without one takes the next integer"
	case "uuid":
		return "a create without one takes a uuid seeded by its body"
	case "string":
		return "a create without one takes the next integer, as a string"
	}
	return ""
}

// notComputed returns the fields that a create fills in and the mock does not compute. These
// are the nested fields that it fills when the body leaves them out, and the top-level fields
// that new() fills. A field pinned to one value is not in the list, at any depth.
func (w *writePlan) notComputed() []string {
	var out []string
	for _, f := range slices.Concat(w.fills, w.computed) {
		if !f.pinned {
			out = append(out, f.String())
		}
	}
	slices.Sort(out)
	return out
}

func (w *writePlan) describe() string {
	out := w.kind.String()
	switch {
	case w.byBody:
		out += " the record its body's " + w.store.key + " names"
	case w.kind == writePatch && w.merge:
		out += ", or merges a merge patch"
	}
	return out
}
