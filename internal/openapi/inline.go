package openapi

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A generated route writes out in its own file what it once called in a library of its
// own, as a person who writes the route by hand would. This covers:
//   - the fields of the request body
//   - the fields that a write keeps
//   - whether a record sits under the parents of the path
//   - a path parameter read as a number
//   - a Location
//   - the values that a create fills in below the top
//   - the URLs of the callbacks in the spec
//
// Each is plain Jsonnet over the request and liar's libraries. It is specific to the one
// operation that it is written for, so a reader needs only the file to follow it.

// keyRef returns a placeholder for the response that an operation answers under key. The
// emitter puts it in a status expression before it knows what that response carries.
// answerFor resolves each placeholder.
func keyRef(key string) string { return "\x00" + key + "\x00" }

var keyRefs = regexp.MustCompile("\x00([^\x00]*)\x00")

// answerFor returns the Jsonnet for the response that o answers under key. It is the
// declared response, or else the default response of the spec with that status, or else a
// response with no body. Only a success carries what the operation writes and the
// callbacks that it sends. A refusal, a status that Prefer asks for, and a record that
// does not exist never carry them. In those cases http.answer does not read this response.
func answerFor(o *operation, key, write string) string {
	status := 0
	var out string
	if r, ok := o.response(key); ok {
		status, out = r.status, "responses"+fieldAccess(key)
	} else {
		status, _ = strconv.Atoi(key)
		if _, ok := o.response("default"); ok {
			out = fmt.Sprintf("responses.default { status: %d }", status)
		} else {
			out = fmt.Sprintf("http.empty(%d)", status)
		}
	}
	if status < 200 || status >= 300 {
		return out
	}
	var with []string
	if write != "" {
		with = append(with, "store: "+write)
	}
	if len(o.callbacks) > 0 {
		with = append(with, "send: callbacks("+out+")")
	}
	if len(with) == 0 {
		return out
	}
	return out + " { " + strings.Join(with, ", ") + " }"
}

// resolveKeys returns def with each keyRef replaced by the response that it stands for.
func resolveKeys(o *operation, def, write string) string {
	return keyRefs.ReplaceAllStringFunc(def, func(m string) string {
		return answerFor(o, m[1:len(m)-1], write)
	})
}

// response returns the response of o that is declared under key. The result is false if
// there is none.
func (o *operation) response(key string) (response, bool) {
	for _, r := range o.responses {
		if r.key == key {
			return r, true
		}
	}
	return response{}, false
}

// bodyAt returns the Jsonnet for the value at path inside v. The Jsonnet gives null if
// the path leads nowhere.
func bodyAt(v string, path []string) string {
	switch len(path) {
	case 0:
		return v
	case 1:
		return fmt.Sprintf("if std.isObject(%s) then std.get(%s, %s) else null", v, v, literal(path[0]))
	}
	return fmt.Sprintf("std.foldl(function(v, k) if std.isObject(v) then std.get(v, k) else null, %s, %s)", literalLine(stringsAny(path)), v)
}

// emitFields returns the Jsonnet for the record fields that a request body sends. These
// are the fields of the object at f.at. The result leaves out the readOnly fields, which the
// client does not set. It also leaves out a null that the client sends for a field that the
// record cannot hold null in. It is {} if the body holds no object there.
func emitFields(f fieldsValue) string {
	body := "req.body"
	if len(f.at) > 0 {
		body = "body"
	}
	var out string
	switch {
	case len(f.unset) > 0:
		var conds []string
		if len(f.ignore) > 0 {
			conds = append(conds, fmt.Sprintf("!std.member(%s, k)", literalLine(stringsAny(f.ignore))))
		}
		conds = append(conds, fmt.Sprintf("!(std.member(%s, k) && %s[k] == null)", literalLine(stringsAny(f.unset)), body))
		out = fmt.Sprintf("{ [k]: %s[k] for k in std.objectFields(%s) if %s }", body, body, strings.Join(conds, " && "))
	case len(f.ignore) > 0:
		out = removeFields(body, f.ignore)
	default:
		out = body
	}
	out = fmt.Sprintf("if std.isObject(%s) then %s else {}", body, out)
	if len(f.at) > 0 {
		out = fmt.Sprintf("local body = %s; %s", bodyAt("req.body", f.at), out)
	}
	return out
}

// keptOver returns the Jsonnet for x with the fields in keep copied from the record
// found. These are its key, the fields that the server sets, and the parents that it sits
// under. A write then cannot move a record or rewrite them. If nothing was found, x stays
// as it is. The write is not made, and a response that Prefer asks for still has
// something to show.
func keptOver(x string, keep []string) string {
	if len(keep) == 0 {
		return x
	}
	return fmt.Sprintf("if found == null then %s else %s + { [k]: found[k] for k in %s if k in found }", x, x, literalLine(stringsAny(keep)))
}

// under returns the Jsonnet condition that holds if the record rec sits under the parents
// that the path of the request names. The parameter of each parent must equal the string
// that the field of the record prints as.
func under(rec string, parents []parentKey) string {
	parts := make([]string, len(parents))
	for i, p := range parents {
		parts[i] = fmt.Sprintf("%s in %s && std.toString(%s%s) == req.path%s", literal(p.field), rec, rec, fieldAccess(p.field), fieldAccess(p.param))
	}
	return strings.Join(parts, " && ")
}

// typed returns the Jsonnet that converts s, the string of a path parameter, to the value
// that a record field of type typ holds. The parameter is checked against its schema
// before the response of the route is read. So a string that does not read as typ gets
// here only under a status that Prefer asks for.
func typed(s, typ string) string {
	switch typ {
	case "integer":
		return "std.parseInt(" + s + ")"
	case "number":
		return "std.parseJson(" + s + ")"
	case "boolean":
		return s + " == 'true'"
	}
	return s
}

// requestPath is the Jsonnet for the path of the request, without its query. It is used
// as a Location where no record exists.
const requestPath = "std.split(req.target, '?')[0]"

// locationOf returns the Jsonnet for the path of the record that id names. The path is
// below the path of the request.
func locationOf(id string) string {
	return fmt.Sprintf("std.rstripChars(%s, '/') + '/' + url.encode(std.toString(%s))", requestPath, id)
}

// isJSONPatch is the Jsonnet condition that holds if a request sends a JSON Patch and not
// a merge patch.
const isJSONPatch = "std.length(std.findSubstr('json-patch', std.asciiLower(std.get(req.headers, 'Content-Type', '')))) > 0"

// freshUUID is the local function that a route binds if it creates a record keyed by a
// uuid. The function returns a uuid that no record of the collection holds. It is seeded
// by the record that the create was sent, so the same requests mint the same uuids.
const freshUUID = `// A uuid no record of the collection holds, seeded by the record a create was sent, so the
// same requests mint the same ones.
local freshUuid(collection, fields, n=0) =
  local u = uuid.v4(collection + ':' + std.manifestJsonMinified(fields) + ':' + n);
  if store.get(collection, u) == null then u else freshUuid(collection, fields, n + 1);
`

// emitFilled writes the Jsonnet that binds proposed to drawn, the record that a create
// stores. What the create leaves out below the top is filled in. That is the field of
// each fill, where the object at its path lacks it. The record stored and the record that
// every later read answers are then the same, and the record is valid. The value of a fill
// is drawn from a seed of the key of the record. The seed is derived once for each fill,
// in order, and once for each item of a list. So the same requests draw the same values.
func emitFilled(b *strings.Builder, drawn string, sp *storePlan, fills []fill) {
	fmt.Fprintf(b, "local drawn = %s;\n", drawn)
	key := "drawn" + fieldAccess(sp.key)
	if sp.keyType == "integer" || sp.keyType == "number" {
		fmt.Fprintf(b, "local base = %s;\n", key)
	} else {
		fmt.Fprintf(b, "local base = if std.isNumber(std.get(drawn, %s)) then %s else std.parseHex(std.substr(std.md5(std.toString(std.get(drawn, %s))), 0, 8));\n", literal(sp.key), key, literal(sp.key))
	}
	refs := make([]fillRef, len(fills))
	for i, f := range fills {
		refs[i] = fillRef{f: f, rest: f.at, seed: fmt.Sprintf("rand.derive(base, %d)", i+1)}
	}
	b.WriteString("// What the body leaves out below the top, filled in so the record stored is valid.\n")
	fmt.Fprintf(b, "local proposed = %s;\n", fillObject("drawn", refs, 0))
}

// fillRef is a fill on its way down to the object that it fills. It holds what is left of
// the path of the fill, and the Jsonnet for its seed at that point.
type fillRef struct {
	f    fill
	rest []any
	seed string
}

// fillObject returns the Jsonnet for v, an object, with refs filled in below it.
func fillObject(v string, refs []fillRef, depth int) string {
	out := v
	var names []string
	byName := map[string][]fillRef{}
	for _, r := range refs {
		if len(r.rest) == 0 {
			value := expr(r.f.v)
			if strings.Contains(value, "seed") {
				value = fmt.Sprintf("local seed = %s; %s", r.seed, value)
			}
			out += fmt.Sprintf("\n+ (if %s in %s then {} else { %s: %s })", literal(r.f.field), v, fieldName(r.f.field), value)
			continue
		}
		// fillValue passes the items of a list on, so what is left here names a field.
		name, ok := r.rest[0].(string)
		if !ok {
			continue
		}
		if _, ok := byName[name]; !ok {
			names = append(names, name)
		}
		byName[name] = append(byName[name], fillRef{f: r.f, rest: r.rest[1:], seed: r.seed})
	}
	for _, name := range names {
		inner := v + fieldAccess(name)
		out += fmt.Sprintf("\n+ (if %s in %s then {\n%s: %s,\n} else {})", literal(name), v, fieldName(name), fillValue(inner, byName[name], depth))
	}
	if v == "drawn" {
		return out // the record a create builds, an object by construction
	}
	return fmt.Sprintf("if !std.isObject(%s) then %s else\n%s", v, v, out)
}

// fillValue returns the Jsonnet for v, the value at the path of a fill so far. If the path
// goes on through a list, the result is a list whose items are each filled. Otherwise it
// is an object.
func fillValue(v string, refs []fillRef, depth int) string {
	if !slices.ContainsFunc(refs, func(r fillRef) bool { return len(r.rest) > 0 && r.rest[0] == nil }) {
		return fillObject(v, refs, depth)
	}
	item, i := "item", "i"
	if depth > 0 {
		item, i = fmt.Sprintf("item%d", depth+1), fmt.Sprintf("i%d", depth+1)
	}
	inner := make([]fillRef, len(refs))
	for k, r := range refs {
		inner[k] = fillRef{f: r.f, rest: r.rest[1:], seed: fmt.Sprintf("rand.derive(%s, %s + 1)", r.seed, i)}
	}
	return fmt.Sprintf("if !std.isArray(%s) then %s else [\nlocal %s = %s[%s];\n%s\nfor %s in std.range(0, std.length(%s) - 1)\n]",
		v, v, item, v, i, fillObject(item, inner, depth+1), i, v)
}

// emitCallbacks writes the Jsonnet that binds callbacks(res). That function returns the
// requests that the callbacks of the spec send with the success res of the operation.
// Each request goes to the URL that its runtime expression names, read from the request
// or from res. A request is left out if the expression names nothing, or names a URL that
// is not http or https. A client that names no callback URL is asking for no callback,
// and it must not get a 500.
func emitCallbacks(b *strings.Builder, o *operation) {
	var exprs []string
	for _, c := range o.callbacks {
		for _, e := range expressions(c.key) {
			if !slices.Contains(exprs, e) && named(e, o.path) {
				exprs = append(exprs, e)
			}
		}
	}
	b.WriteString("// What the spec's callbacks send after a success, each to the URL its runtime expression\n")
	b.WriteString("// names in the request or the response; one whose URL names nothing is not sent.\n")
	b.WriteString("local callbacks(res) =\n")
	if len(exprs) > 0 {
		b.WriteString("local named = std.mapWithKey(function(k, v) if std.isNumber(v) then std.toString(v) else if std.isString(v) then v else null, {\n")
		for _, e := range exprs {
			fmt.Fprintf(b, "%s: %s,\n", literal(e), expressionValue(e, o))
		}
		b.WriteString("});\n")
	}
	b.WriteString("[c for c in [\n")
	for _, c := range o.callbacks {
		url, guards := callbackURL(c.key, o.path)
		fields := append([]string{"url: " + url}, sentFields(c)...)
		sent := "{ " + strings.Join(fields, ", ") + " }"
		if len(guards) > 0 {
			sent = fmt.Sprintf("if %s then %s", strings.Join(guards, " && "), sent)
		}
		fmt.Fprintf(b, "// %s\n%s,\n", commented(c.name), sent)
	}
	b.WriteString("] if c != null && url.isHttp(c.url)];\n")
}

// named reports whether e may name nothing. The expressions $url and $method, and the
// parameters of the path that the route is at, always have a value.
func named(e, path string) bool {
	if name, ok := strings.CutPrefix(e, "$request.path."); ok {
		return !strings.Contains(path, "{"+name+"}")
	}
	return e != "$url" && e != "$method"
}

// callbackURL returns the Jsonnet for the URL in key, and the guards that must hold for
// the request or the response to name it. The argument path is the path that the route
// is at.
func callbackURL(key, path string) (string, []string) {
	part := func(e string) (string, []string) { return urlPart(e, path) }
	if strings.HasPrefix(key, "$") {
		return part(key)
	}
	pieces := strings.Split(key, "{")
	var parts, guards []string
	if pieces[0] != "" {
		parts = append(parts, literal(pieces[0]))
	}
	for _, p := range pieces[1:] {
		end := strings.IndexByte(p, '}')
		v, g := part(p[:end])
		parts = append(parts, v)
		guards = append(guards, g...)
		if text := p[end+1:]; text != "" {
			parts = append(parts, literal(text))
		}
	}
	return strings.Join(parts, " + "), slices.Compact(guards)
}

// urlPart returns the Jsonnet for one expression in the URL of a callback, and its guard.
func urlPart(e, path string) (string, []string) {
	switch e {
	case "$url":
		return "req.scheme + '://' + req.authority + req.target", nil
	case "$method":
		return "req.method", nil
	}
	if name, ok := strings.CutPrefix(e, "$request.path."); ok && !named(e, path) {
		return "req.path" + fieldAccess(paramName(name)), nil
	}
	v := "named[" + literal(e) + "]"
	return v, []string{v + " != null"}
}

// expressionValue returns the Jsonnet for what the runtime expression e names. It reads
// from the request, or from res, the response that the callback follows. The Jsonnet
// gives null if e names nothing.
func expressionValue(e string, o *operation) string {
	after := func(prefix string) (string, bool) { return strings.CutPrefix(e, prefix) }
	if name, ok := after("$request.path."); ok {
		// The router names a parameter as an identifier, and the name in a spec may not be one.
		return fmt.Sprintf("std.get(req.path, %s)", literal(paramName(name)))
	}
	if name, ok := after("$request.query."); ok {
		return fmt.Sprintf("std.get(req.query, %s)", literal(name))
	}
	if name, ok := after("$request.header."); ok {
		return fmt.Sprintf("std.get(req.headers, %s)", literal(http.CanonicalHeaderKey(name)))
	}
	if ptr, ok := after("$request.body#"); ok {
		return bodyAt("req.body", pointerTokens(ptr))
	}
	if name, ok := after("$response.header."); ok {
		// A header is matched in any case, as HTTP compares header names. The route writes
		// the spelling that the response uses.
		if r, ok := o.response(o.defaultKey); ok {
			for _, h := range r.headers {
				if strings.EqualFold(h.name, name) {
					name = h.name
				}
			}
		}
		return fmt.Sprintf("std.get(std.get(res, 'headers', {}), %s)", literal(name))
	}
	if ptr, ok := after("$response.body#"); ok {
		return bodyAt("std.get(res, 'body')", pointerTokens(ptr))
	}
	return "null"
}

// pointerTokens returns the reference tokens of a JSON Pointer (RFC 6901), unescaped.
func pointerTokens(ptr string) []string {
	if ptr == "" {
		return nil
	}
	tokens := strings.Split(ptr, "/")[1:]
	for i, t := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	return tokens
}
