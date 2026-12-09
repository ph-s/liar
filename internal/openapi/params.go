package openapi

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// paramCheck is a parameter that an operation checks a request against. The parameter
// must be present if the spec requires it. Its value, read as the type of its schema,
// must be valid against that schema.
type paramCheck struct {
	in       string // query, header or path
	name     string // as req names it: a header canonically, a path parameter as the router does
	required bool
	typ      string // what the value is read as before it is checked: integer, number, boolean or string
	// The items of an array are each read as typ. They come from every value that a
	// repeated query key has (explode), or from the one value split at delimiter.
	array     bool
	explode   bool
	delimiter string
	schema    any      // as JSON Schema
	deps      []string // the schema/ files it refers to, by stem
	invalid   string   // the declared status that answers a value breaking it
	// fields applies to a querystring parameter. For each field of the decoded query
	// string, it gives what the field is read as, if that is not the string itself. The
	// entry is a type name, or { items } for an array, which takes every value of its key.
	fields map[string]any
}

// ignoredHeaders lists the header parameters that OpenAPI says a tool ignores. The
// Accept, Content-Type and Authorization headers of the request already say what these
// parameters would.
var ignoredHeaders = map[string]bool{"Accept": true, "Content-Type": true, "Authorization": true}

// paramChecks returns the parameters of an operation that the mock checks. They are in
// the order the spec declares them, with the parameters of the operation before those of
// its path. A cookie parameter is not checked. A parameter described by content instead
// of a schema is not checked either, except OpenAPI 3.2's querystring, which is only
// ever described by content.
//
// A value that breaks its parameter is refused with the status that a body breaking its
// schema gets. That is the declared 400, else 422, else the first other 4xx, else a bare
// 400. A path parameter is the exception: it is always refused as a 404, because a 404 is
// the status for a path that names nothing. http.answer answers the declared 404, else the
// default, else a bare 404.
func (a *analyzer) paramChecks(item, op map[string]any, pattern string, declared map[string]bool) ([]paramCheck, error) {
	params, err := a.parameters(item, op)
	if err != nil {
		return nil, err
	}
	var out []paramCheck
	for _, prm := range params {
		check := a.schemaCheck
		if str(prm["in"]) == "querystring" {
			check = a.queryStringCheck
		}
		c, ok, err := check(prm, pattern, declared)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, c)
		}
	}
	return out, nil
}

// schemaCheck returns the check for a parameter described by a schema. The result is
// false if there is nothing to check.
func (a *analyzer) schemaCheck(prm map[string]any, pattern string, declared map[string]bool) (paramCheck, bool, error) {
	raw, ok := prm["schema"]
	if !ok {
		return paramCheck{}, false, nil
	}
	c, ok := checkAt(prm, pattern, declared)
	if !ok {
		return paramCheck{}, false, nil
	}
	sm := obj(a.resolved(raw))
	if schemaType(sm) == "object" {
		return paramCheck{}, false, nil // a deepObject or exploded object, whose keys are not read back here
	}
	c.typ = scalarType(sm)
	if schemaType(sm) == "array" {
		c.array = true
		c.typ = scalarType(obj(a.resolved(sm["items"])))
		c.explode, c.delimiter = arrayStyle(prm)
	}
	converted, err := a.toJSONSchema(raw, 0)
	if err != nil {
		return paramCheck{}, false, fmt.Errorf("parameter %s: %w", c.name, err)
	}
	if !c.required && c.typ == "string" && !c.array && accepts(obj(converted)) {
		return paramCheck{}, false, nil // any string passes, so there is nothing to check
	}
	c.schema = converted
	c.deps = a.schemaDeps(converted)
	return c, true, nil
}

// queryStringCheck returns the check for an OpenAPI 3.2 querystring parameter, which is
// the whole query string as one value. The query string is decoded as a form into an
// object of its fields. Each field is read as the type of its schema, and the object is
// checked against the schema of the parameter. The result is false if the parameter is
// not described as application/x-www-form-urlencoded. That is the one media type that a
// query string decodes as without a reader of its own. Such a parameter is not checked,
// as a cookie is not.
func (a *analyzer) queryStringCheck(prm map[string]any, _ string, declared map[string]bool) (paramCheck, bool, error) {
	content := obj(prm["content"])
	var raw any
	found := false
	for _, mt := range slices.Sorted(maps.Keys(content)) {
		if media := obj(content[mt]); !found && mediaBase(mt) == "application/x-www-form-urlencoded" {
			raw, found = media["schema"], media["schema"] != nil
		}
	}
	if !found {
		return paramCheck{}, false, nil
	}
	c := paramCheck{in: "querystring", name: str(prm["name"]), invalid: invalidKey(declared)}
	c.required, _ = prm["required"].(bool)
	for field, s := range a.properties(raw) {
		sm := obj(a.resolved(s))
		switch {
		case schemaType(sm) == "array":
			if c.fields == nil {
				c.fields = map[string]any{}
			}
			c.fields[field] = map[string]any{"items": scalarType(obj(a.resolved(sm["items"])))}
		case scalarType(sm) != "string":
			if c.fields == nil {
				c.fields = map[string]any{}
			}
			c.fields[field] = scalarType(sm)
		}
	}
	converted, err := a.toJSONSchema(raw, 0)
	if err != nil {
		return paramCheck{}, false, fmt.Errorf("parameter %s: %w", c.name, err)
	}
	c.typ = "string"
	c.schema = converted
	c.deps = a.schemaDeps(converted)
	return c, true, nil
}

// checkAt returns the part of the check for prm that depends on where the parameter is
// sent. That part is the name that req knows the parameter by, whether a request must
// send it, and the status that refuses a value that breaks it. The result is false if
// the mock does not check the parameter. This applies to a cookie, to a header that
// OpenAPI says a tool ignores, and to a path parameter that the route pattern lacks.
func checkAt(prm map[string]any, pattern string, declared map[string]bool) (paramCheck, bool) {
	c := paramCheck{in: str(prm["in"]), name: str(prm["name"]), invalid: invalidKey(declared)}
	c.required, _ = prm["required"].(bool)
	switch c.in {
	case "query":
	case "header":
		c.name = http.CanonicalHeaderKey(c.name)
		if ignoredHeaders[c.name] {
			return paramCheck{}, false
		}
	case "path":
		c.name = paramName(c.name)
		if !strings.Contains(pattern, "{"+c.name+"}") {
			return paramCheck{}, false
		}
		c.required = false // the router has matched it already
		// A path that does not read as its parameters names nothing. It is answered as a
		// record that does not exist, so /notes/abc is answered as /notes/999. This holds on
		// every method, whether or not the operation declares a 404. If it does not,
		// http.answer answers its default at 404, or a bare 404 if there is none. The
		// rejected alternatives are the body's 400 first, or a 404 only where declared. Both
		// made one URL answer differently by method and differently from a missing id.
		c.invalid = "404"
	default:
		return paramCheck{}, false
	}
	return c, true
}

// schemaDeps returns the stems of the schema/ files that a converted schema refers to,
// directly or through other files.
func (a *analyzer) schemaDeps(converted any) []string {
	var deps []string
	for _, ref := range refsIn(converted) {
		if stem := strings.TrimSuffix(strings.SplitN(ref, "#", 2)[0], ".json"); a.schemas[stem] != nil {
			deps = append(deps, stem)
			deps = append(deps, a.closure(stem)...)
		}
	}
	return sortedUnique(deps)
}

// annotations holds the keywords that describe a value and do not constrain it.
var annotations = map[string]bool{
	"type": true, "format": true, "title": true, "description": true, "default": true, "examples": true,
	"example": true, "deprecated": true, "readOnly": true, "writeOnly": true, "$comment": true,
}

// accepts reports whether the converted string schema s allows any string. That holds if
// s has only its type and annotations.
func accepts(s map[string]any) bool {
	for k := range s {
		if !annotations[k] && !strings.HasPrefix(k, "x-") {
			return false
		}
	}
	return true
}

// scalarType returns what the string of a parameter is read as for schema s. It is the
// type of s if that is an integer, a number or a boolean. Otherwise the string is used
// as it is.
func scalarType(s map[string]any) string {
	switch t := schemaType(s); t {
	case "integer", "number", "boolean":
		return t
	}
	return "string"
}

// arrayStyle returns how the items of an array parameter are sent, as its style and
// explode say. A query parameter in the form style that explodes sends repeated keys.
// This is the default. Any other parameter sends one value, and the delimiter of the
// style separates the items.
func arrayStyle(prm map[string]any) (explode bool, delimiter string) {
	in := str(prm["in"])
	style := str(prm["style"])
	if style == "" {
		style = "simple"
		if in == "query" {
			style = "form"
		}
	}
	explode = style == "form"
	if e, ok := prm["explode"].(bool); ok {
		explode = e
	}
	if in != "query" {
		explode = false
	}
	if explode {
		return true, ""
	}
	switch style {
	case "spaceDelimited":
		return false, " "
	case "pipeDelimited":
		return false, "|"
	}
	return false, ","
}

func sortedUnique(ss []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range ss {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out
}
