package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The security requirements of an operation become one step that every route shares,
// in lib/authorize.libsonnet. The file has two parts. The first is a function for each
// scheme that says whether a request carries its credential. Each function has a mark
// for the author and returns true until the author writes it. The second is a table of
// what each operation requires. liar.jsonnet wraps the routes with the step. If no
// requirement admits a request, the route does not run. The request is answered with the
// 401 of the operation. If the operation declares a 403 and no 401, it is answered with
// the 403 instead. Two alternatives were rejected. One is a check in each route, which
// would mark every operation for what is one fact about a scheme. The other is to check a
// credential from the start, which would refuse every request that a test of the mock
// sends today.

// authorizePlan is the plan for lib/authorize.libsonnet.
type authorizePlan struct {
	schemes  []authScheme            // by name
	requires map[string]authRequires // by "<METHOD> <pattern>"
}

type authScheme struct {
	name, mark string
}

// authRequires is what one operation requires. A request passes if it meets any one of
// the requirements, and a requirement is met if every scheme it names is met. Otherwise
// the request is answered with status.
type authRequires struct {
	any    [][]string
	status int
}

// authorize returns the plan for lib/authorize.libsonnet, built from the security of the
// served operations. It returns nil if no operation requires anything. A requirement that
// names no scheme makes the other requirements optional, so an operation with one is
// left open.
func (a *analyzer) authorize(entries []pathEntry) *authorizePlan {
	p := &authorizePlan{requires: map[string]authRequires{}}
	for _, e := range entries {
		for _, method := range e.methods {
			if r, ok := a.required(e, method); ok {
				p.requires[sentAs(method)+" "+e.pattern] = r
			}
		}
	}
	if len(p.requires) == 0 {
		return nil
	}
	used := map[string]bool{}
	for _, r := range p.requires {
		for _, req := range r.any {
			for _, s := range req {
				used[s] = true
			}
		}
	}
	defs := obj(obj(a.spec.root["components"])["securitySchemes"])
	for _, name := range slices.Sorted(maps.Keys(used)) {
		def, _ := a.spec.deref(defs[name])
		p.schemes = append(p.schemes, authScheme{name: name, mark: schemeMark(name, def)})
	}
	return p
}

// required returns what the operation for method on e requires, with its status. The
// result is false if the operation is not served or requires nothing.
func (a *analyzer) required(e pathEntry, method string) (authRequires, bool) {
	op := e.op(method)
	if e.why != "" || op == nil {
		return authRequires{}, false
	}
	req, ok := a.requirements(op)
	if !ok {
		return authRequires{}, false
	}
	status := 401
	if r := obj(op["responses"]); r["401"] == nil && r["403"] != nil {
		status = 403
	}
	return authRequires{any: req, status: status}, true
}

// requirements returns the security requirements of op, or those of the spec if op
// declares none. Each requirement is the sorted names of its schemes. The result is
// false if nothing is required or if one requirement is empty.
func (a *analyzer) requirements(op map[string]any) ([][]string, bool) {
	security, declared := op["security"]
	if !declared {
		security = a.spec.root["security"]
	}
	var out [][]string
	for _, raw := range asList(security) {
		r := obj(raw)
		if len(r) == 0 {
			return nil, false
		}
		out = append(out, slices.Sorted(maps.Keys(r)))
	}
	return out, len(out) > 0
}

// schemeMark returns the mark for the function of a scheme. It tells the author what
// to write, which is the credential that a request carries for the scheme, as the
// definition of the scheme says.
func schemeMark(name string, def map[string]any) string {
	what := "the credential " + name + " asks for"
	switch str(def["type"]) {
	case "apiKey":
		what = "the " + str(def["name"]) + " " + cmp.Or(str(def["in"]), "header")
	case "http":
		what = "an Authorization: " + titleWord(cmp.Or(str(def["scheme"]), "Bearer")) + " credential"
	case "oauth2", "openIdConnect":
		what = "an Authorization: Bearer token"
	case "mutualTLS":
		// liar serve does not see a client certificate, so there is nothing to write. The
		// only instruction is to leave the function as it is.
		return "leave this true: liar serve does not see a client certificate."
	}
	return "return whether req carries " + what + "."
}

func titleWord(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
}

func emitAuthorize(p *authorizePlan) string {
	var b strings.Builder
	b.WriteString(`// Who may call each operation, from the spec's securitySchemes and security. liar import
// wrote it; it is yours to edit.
//
// Each scheme says whether a request carries its credential, and is true until you write what it
// checks, so every request is let through as before. liar.jsonnet wraps the routes with wrap:
// an operation below whose requirements none is met, every scheme of one carrying its credential,
// is answered its status before its route runs.
local http = import 'liar/http.libsonnet';

local schemes = {
`)
	for _, s := range p.schemes {
		fmt.Fprintf(&b, "  // TODO(liar): %s\n  %s(req): true,\n", commented(s.mark), literal(s.name))
	}
	b.WriteString("};\n\nlocal requires = {\n")
	for _, k := range slices.Sorted(maps.Keys(p.requires)) {
		r := p.requires[k]
		alts := make([]string, len(r.any))
		for i, req := range r.any {
			names := make([]string, len(req))
			for j, s := range req {
				names[j] = literal(s)
			}
			alts[i] = "[" + strings.Join(names, ", ") + "]"
		}
		fmt.Fprintf(&b, "  %s: { status: %d, any: [%s] },\n", literal(k), r.status, strings.Join(alts, ", "))
	}
	b.WriteString(`};

local met(req, any) = std.length([r for r in any if std.length([s for s in r if !schemes[s](req)]) == 0]) > 0;
local call(h, req) = if std.isFunction(h) then h(req) else h;

{
  // routes, each handler answering its operation's status first where no requirement is met.
  wrap(routes):: {
    [p]: {
      [m]:
        local h = routes[p][m];
        local k = m + ' ' + p;
        if !std.objectHas(requires, k) then h
        else function(req) if met(req, requires[k].any) then call(h, req) else http.empty(requires[k].status)
      for m in std.objectFields(routes[p])
    }
    for p in std.objectFields(routes)
  },
}
`)
	return b.String()
}
