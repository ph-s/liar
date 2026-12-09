package router

import (
	"net/url"
	"strings"
)

// Lookup returns the most specific route that matches path, and the path
// parameters it extracted. The last result is false if no route matches.
//
// Lookup ignores the method, because matching is path-first. The caller
// checks Route.Methods for the request's method and answers 405 on a mismatch.
//
// path is the escaped request path (http.Request.URL.EscapedPath(), not
// .Path). The parameters come back decoded. See splitPath for why.
//
// Two rules are fixed and not configurable. One trailing slash on the request
// path is ignored, so "/users/" reaches "/users". A {name...} wildcard needs
// at least one segment, so "/files" does not reach "/files/{path...}".
func (t *Table) Lookup(path string) (*Route, map[string]string, bool) {
	reqSegs, ok := splitPath(path)
	if !ok {
		return nil, nil, false
	}
	for i := range t.routes {
		r := &t.routes[i]
		if params, ok := match(r.Pattern, reqSegs); ok {
			return r, params, true
		}
	}
	return nil, nil, false
}

// match reports whether p matches reqSegs by shape. It also returns the
// extracted path parameters, including the capture of a trailing wildcard.
func match(p Pattern, reqSegs []string) (map[string]string, bool) {
	hasWildcard := len(p.Segments) > 0 && p.Segments[len(p.Segments)-1].Kind == KindWildcard
	fixedLen := len(p.Segments)
	if hasWildcard {
		fixedLen--
		// The wildcard itself needs at least one segment.
		if len(reqSegs) <= fixedLen {
			return nil, false
		}
	} else if len(reqSegs) != fixedLen {
		return nil, false
	}

	// Check the literals first, in a pass that allocates nothing. Lookup calls
	// match once per route in the table, and most calls fail on the first
	// literal segment. Building the params map before the pattern is known to
	// match wasted one map per non-matching route per request.
	for i := range fixedLen {
		if seg := p.Segments[i]; seg.Kind == KindLiteral && reqSegs[i] != seg.Name {
			return nil, false
		}
	}

	params := make(map[string]string, len(p.Segments))
	for i := range fixedLen {
		if seg := p.Segments[i]; seg.Kind == KindParam {
			params[seg.Name] = reqSegs[i]
		}
	}
	if hasWildcard {
		params[p.Segments[len(p.Segments)-1].Name] = strings.Join(reqSegs[fixedLen:], "/")
	}
	return params, true
}

// splitPath splits a request path into segments after it strips one trailing
// "/". Pattern parsing never normalizes, so only the request side does this,
// on purpose.
//
// path is the escaped form (http.Request.URL.EscapedPath). splitPath splits it
// first and then unescapes each segment. Splitting the decoded path (which is
// what URL.Path holds) does not work, because an encoded slash then looks like
// a real one. "/users/a%2Fb" became two segments and could never match
// "/users/{id}". Decoding after the split lets a path parameter hold a value
// that contains "/".
func splitPath(path string) ([]string, bool) {
	if !strings.HasPrefix(path, "/") {
		return nil, false
	}
	if len(path) > 1 && strings.HasSuffix(path, "/") {
		path = path[:len(path)-1]
	}
	if path == "/" {
		return []string{}, true
	}
	segs := strings.Split(path[1:], "/")
	for i, s := range segs {
		// Only a malformed escape sequence fails here, and net/http rejects
		// most of those before a handler runs. Treating it as no match gives
		// a 404. The alternative, a 500, would blame the server for the
		// client's own URL.
		decoded, err := url.PathUnescape(s)
		if err != nil {
			return nil, false
		}
		segs[i] = decoded
	}
	return segs, true
}
