package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// clientError is a mistake made by the caller and not by the router file.
// respondError makes one type assertion against this interface instead of a
// chain of per-type checks. A new client-error kind then costs one type and
// nothing else. Every kind is answered in one place (answerClient), where the
// router's onError:: can also reshape it.
type clientError interface {
	error
	// answer returns liar's own response to the mistake. It is on the
	// interface so a new client-error kind cannot be added without naming its
	// status and marker.
	answer() clientAnswer
}

// clientAnswer is liar's own answer to a client's mistake. It is also what the
// router's onError:: is handed to reshape the answer.
type clientAnswer struct {
	tag    marker
	status int
	// body is the Problem Details that liar answers with when onError:: is
	// absent or fails.
	body map[string]any
	// header is liar's own. It is set whatever onError:: returns. The Allow
	// header of a 405 is one.
	header http.Header
	// input is what onError:: is handed beyond marker, status, message, method
	// and path. It holds what body carries besides the message, or what header
	// says.
	input map[string]any
}

// badRequestError is a client mistake, such as an unparseable body, and not a
// config error. It becomes a 400 with a plain message. It is not dressed up
// as a Jsonnet failure.
type badRequestError struct{ msg string }

func (e *badRequestError) Error() string { return e.msg }

func (e *badRequestError) answer() clientAnswer {
	return clientAnswer{tag: tagBadRequest, status: http.StatusBadRequest, body: problem(http.StatusBadRequest, e.msg, nil)}
}

// requestTooLargeError is a body over the configured cap. It differs from a
// malformed body, so it gets its own status (413) and not a 400.
type requestTooLargeError struct{ limit int64 }

func (e *requestTooLargeError) Error() string {
	return fmt.Sprintf("request body exceeds the %d-byte limit", e.limit)
}

func (e *requestTooLargeError) answer() clientAnswer {
	return clientAnswer{
		tag: tagTooLarge, status: http.StatusRequestEntityTooLarge, body: problem(http.StatusRequestEntityTooLarge, e.Error(), nil),
		input: map[string]any{"limit": e.limit},
	}
}

// notFoundError is a path that no pattern matches. nearest lists what the 404
// offers instead (router.Table.Nearest).
type notFoundError struct {
	method, path string
	nearest      []string
}

func (e *notFoundError) Error() string {
	return fmt.Sprintf("no route matches %s %s", e.method, e.path)
}

func (e *notFoundError) answer() clientAnswer {
	// nearest is always present, and is an empty list when nothing is close.
	// A client then reads one shape. The answer says outright that nothing is
	// close, where a missing member could as well mean nothing looked. It is a
	// member of its own and not part of detail, so a client that matches on
	// the detail text is unaffected by what the list holds.
	nearest := e.nearest
	if nearest == nil {
		nearest = []string{}
	}
	return clientAnswer{
		tag: tagNotFound, status: http.StatusNotFound,
		body:  problem(http.StatusNotFound, e.Error(), map[string]any{"nearest": nearest}),
		input: map[string]any{"nearest": nearest},
	}
}

// methodNotAllowedError is a path that matched a pattern that declares other
// methods. Lookup is path-first, so the error names the matched pattern and
// never falls through to a less specific route. allowed is servableMethods,
// sorted.
type methodNotAllowedError struct {
	method, pattern string
	allowed         []string
}

func (e *methodNotAllowedError) Error() string {
	return fmt.Sprintf("route %s does not allow %s (allowed: %s)", e.pattern, e.method, strings.Join(e.allowed, ", "))
}

func (e *methodNotAllowedError) answer() clientAnswer {
	allow := e.allowed
	if allow == nil {
		allow = []string{}
	}
	return clientAnswer{
		tag: tagMethodNotAllowed, status: http.StatusMethodNotAllowed, body: problem(http.StatusMethodNotAllowed, e.Error(), nil),
		header: http.Header{"Allow": {strings.Join(e.allowed, ", ")}},
		input:  map[string]any{"allow": allow},
	}
}

// proxyError is an upstream that a proxy route names and that could not be
// reached or did not answer.
type proxyError struct {
	route  string
	target *url.URL
	// via is the proxy the request went through. It is "" when the request
	// went direct. This way a failure of the proxy is not read as a failure of
	// the upstream.
	via string
	err error
}

func (e *proxyError) Error() string {
	if e.via != "" {
		return fmt.Sprintf("route %s: proxy to %s through proxy %s failed: %v", e.route, e.target, e.via, e.err)
	}
	return fmt.Sprintf("route %s: proxy to %s failed: %v", e.route, e.target, e.err)
}

func (e *proxyError) Unwrap() error { return e.err }

// errEvaluationTimeout is returned by evaluate when the route did not finish
// within s.timeout. It travels through transact unchanged.
var errEvaluationTimeout = errors.New("route evaluation timed out")

// errClientGone means the request's context ended, either before a VM was
// free or while the route was evaluating.
var errClientGone = errors.New("client gone before the route was answered")

// errStaleGeneration means a reload replaced the generation that the request
// resolved its route against, before the request read the data. serve starts
// the request over.
var errStaleGeneration = errors.New("the router was reloaded under the request")
