package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ph-s/liar/internal/jsonkind"
	"github.com/ph-s/liar/internal/store"
)

// envelope is the object a route resolves to: {status, headers, body, delay,
// store, send}. Only body is required, and stream may replace it. The other
// form is {proxy} alone, where Proxy is set and nothing else is.
type envelope struct {
	Status  int
	Headers http.Header
	Body    json.RawMessage
	// Stream holds the rendered chunks of a `stream`. It is non-nil exactly
	// when the envelope has a stream, including an empty one. Body is unset
	// then.
	Stream []frame
	Delay  time.Duration
	Proxy  *url.URL
	// Writes is what the route asks to change in the written data. The server
	// applies it after the response is fully resolved, never during evaluation.
	Writes store.Writes
	// Send lists, in order, the requests the route asks liar to send after
	// its response is written.
	Send []outbound
}

// envelopeFields is the set of keys an envelope may carry. The decoder
// rejects any other key instead of ignoring it. In a config-driven tool an
// unknown key is a typo ("bodyy"), and silently serving a 200 with no body is
// worse than naming the mistake. Hidden Jsonnet fields (::) never manifest,
// so helpers on the envelope object are unaffected.
var envelopeFields = map[string]bool{"status": true, "headers": true, "body": true, "stream": true, "delay": true, "proxy": true, "store": true, "send": true}

// maxDelay is the largest `delay` a route may set. It is long enough to mock
// a slow dependency. It is short enough that a misread unit fails loudly
// instead of hanging a client for hours. An example is a route that sends a
// value meant as seconds where milliseconds are expected.
const maxDelay = 5 * time.Minute

// decodeEnvelope validates the manifested route result and returns the
// envelope. Every field must be named. A bare value is never read as the
// body, because a real API may answer with a body that has its own status
// field. route is "GET /users". It appears in every message so the user can
// find that route in the router file.
func decodeEnvelope(route string, raw json.RawMessage) (*envelope, error) {
	var fields map[string]json.RawMessage
	// A nil map from a successful unmarshal means the route resolved to JSON
	// null. Without this check, null falls through to the missing-body error
	// below. The advice in that error about `null` would then describe exactly
	// what the user just did.
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("route %s: must resolve to an envelope object {status, headers, body}, got %s", route, jsonkind.OfRaw(raw))
	}

	var unknown []string
	for k := range fields {
		if !envelopeFields[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("route %s: unknown envelope field(s) %s; an envelope has only status, headers, body or stream, delay, store and send, or proxy alone", route, strings.Join(unknown, ", "))
	}

	if rawProxy, ok := fields["proxy"]; ok {
		return decodeProxy(route, rawProxy, fields)
	}
	return decodeResponse(route, fields)
}

// decodeResponse decodes an envelope that describes a response. It checks
// each field and applies the defaults for the fields the envelope leaves out.
func decodeResponse(route string, fields map[string]json.RawMessage) (*envelope, error) {
	env := &envelope{Status: http.StatusOK}

	if rawStatus, ok := fields["status"]; ok {
		status, err := decodeStatus(route, rawStatus)
		if err != nil {
			return nil, err
		}
		env.Status = status
	}

	if rawHeaders, ok := fields["headers"]; ok {
		headers, err := decodeHeaders("route "+route, rawHeaders)
		if err != nil {
			return nil, err
		}
		env.Headers = headers
	} else {
		env.Headers = http.Header{}
	}

	if err := decodeContent(route, env, fields); err != nil {
		return nil, err
	}

	if rawDelay, ok := fields["delay"]; ok {
		delay, err := decodeDelay("route "+route, "delay", rawDelay)
		if err != nil {
			return nil, err
		}
		env.Delay = delay
	}

	if rawStore, ok := fields["store"]; ok {
		writes, err := decodeWrites(route, rawStore)
		if err != nil {
			return nil, err
		}
		env.Writes = writes
	}

	if rawSend, ok := fields["send"]; ok {
		send, err := decodeSend(route, rawSend)
		if err != nil {
			return nil, err
		}
		env.Send = send
	}

	// The Content-Type default is set here and not in render. This way the
	// envelope is fully resolved before serve writes env.Headers, and render
	// never modifies its argument.
	//
	// A bodiless status gets no default on purpose. net/http discards the
	// body anyway, and a mock should not invent a type for a response that
	// has none.
	if !bodiless(env.Status) && env.Headers.Get("Content-Type") == "" {
		env.Headers.Set("Content-Type", defaultContentType)
	}

	return env, nil
}

// decodeContent reads what env sends. It is a body or a stream, and exactly
// one of the two. A stream needs a declared Content-Type, because the type
// says how a chunk is written. A default of JSON would make every chunk a
// string written as it is, and nobody who left the type out meant that. A
// stream also needs a status that has a body, because a body under a bodiless
// status is discarded.
func decodeContent(route string, env *envelope, fields map[string]json.RawMessage) error {
	body, hasBody := fields["body"]
	rawStream, hasStream := fields["stream"]
	switch {
	case hasBody && hasStream:
		return fmt.Errorf("route %s: an envelope has a body or a stream, not both", route)
	case hasBody:
		env.Body = body
		return nil
	case !hasStream:
		return fmt.Errorf("route %s: envelope has no body, and body is required; body null sends the JSON value null; to send no bytes, set body '' and a non-JSON Content-Type", route)
	}
	contentType := env.Headers.Get("Content-Type")
	if contentType == "" {
		return fmt.Errorf("route %s: a stream needs a Content-Type in headers, which says how each chunk is written: text/event-stream, application/x-ndjson, or another type for text written as it is", route)
	}
	if bodiless(env.Status) {
		return fmt.Errorf("route %s: status %d has no body, so it cannot have a stream", route, env.Status)
	}
	frames, err := decodeStream(route, rawStream, contentType)
	if err != nil {
		return err
	}
	env.Stream = frames
	return nil
}

// decodeProxy decodes an envelope that forwards the request instead of
// describing a response. It rejects any field beside proxy. The upstream
// answers with its own status, headers and body, so a status or a body here
// could only be ignored silently.
func decodeProxy(route string, raw json.RawMessage, fields map[string]json.RawMessage) (*envelope, error) {
	var others []string
	for k := range fields {
		if k != "proxy" {
			others = append(others, k)
		}
	}
	if len(others) > 0 {
		slices.Sort(others)
		return nil, fmt.Errorf("route %s: an envelope with proxy has no other field, since the upstream answers with its own status, headers and body; remove %s", route, strings.Join(others, ", "))
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("route %s: proxy must be a URL string, got %s", route, jsonkind.OfRaw(raw))
	}
	target, err := url.Parse(s)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil, fmt.Errorf("route %s: proxy must be an absolute http or https URL such as http://localhost:5173, got %q", route, s)
	}
	return &envelope{Proxy: target}, nil
}

// decodeWrites reads `store`: {collection: {key: record}}. A record is any
// JSON value except null, and null deletes the key. It checks the shape here,
// before anything is applied, so a malformed write is a readable 500 and not
// a half change. The store decides at commit whether a collection exists.
func decodeWrites(route string, raw json.RawMessage) (store.Writes, error) {
	var colls map[string]json.RawMessage
	if err := json.Unmarshal(raw, &colls); err != nil || colls == nil {
		return nil, fmt.Errorf("route %s: store must be an object mapping collection names to objects of writes, got %s", route, jsonkind.OfRaw(raw))
	}
	writes := make(store.Writes, len(colls))
	for name, rawColl := range colls {
		var keys map[string]any
		if err := json.Unmarshal(rawColl, &keys); err != nil || keys == nil {
			return nil, fmt.Errorf("route %s: store.%s must be an object mapping keys to records (null deletes the key), got %s", route, name, jsonkind.OfRaw(rawColl))
		}
		writes[name] = keys
	}
	return writes, nil
}

// wholeNumber decodes an envelope field that must be a whole JSON number. who
// is "route GET /x", which every message starts with. unit, if set, is added
// to the field's description (" of milliseconds").
func wholeNumber(who, field, unit string, raw json.RawMessage) (float64, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("%s: decoding %s: %v", who, field, err)
	}
	n, ok := v.(float64)
	if !ok {
		return 0, fmt.Errorf("%s: %s must be a number%s, got %s", who, field, unit, jsonkind.OfRaw(raw))
	}
	if n != math.Trunc(n) {
		return 0, fmt.Errorf("%s: %s must be a whole number%s, got %v", who, field, unit, n)
	}
	return n, nil
}

func decodeStatus(route string, raw json.RawMessage) (int, error) {
	n, err := wholeNumber("route "+route, "status", "", raw)
	if err != nil {
		return 0, err
	}
	// 1xx is excluded, not merely unsupported. net/http treats WriteHeader
	// with an informational status as an interim response and does not commit
	// the request, which then finishes with an implicit empty 200. A route
	// that declares `status: 100` would silently serve a 200. This check names
	// it as a mistake instead of honouring it wrongly at the socket.
	if n < 200 || n > 599 {
		return 0, fmt.Errorf("route %s: status %v is out of range (200-599); a 1xx status cannot be returned by a route, since it is an interim response and not a result", route, n)
	}
	return int(n), nil
}

// decodeDelay reads `delay` as a whole number of milliseconds. It is how long
// serve waits after evaluation and before it writes the response, once the VM
// that produced the response is back in the pool. It is not evaluation time,
// and --timeout does not bound it. A sleep native would hold a pooled VM for
// the whole duration. --timeout could not interrupt it once Go entered it. It
// would also never fire if Jsonnet's laziness left the call unforced.
//
// A chunk of a stream reads its own delay the same way and to the same bound.
// who is "route GET /x" and field is "delay" or "stream[2].delay".
func decodeDelay(who, field string, raw json.RawMessage) (time.Duration, error) {
	n, err := wholeNumber(who, field, " of milliseconds", raw)
	if err != nil {
		return 0, err
	}
	d := time.Duration(n) * time.Millisecond
	if n < 0 || d > maxDelay {
		return 0, fmt.Errorf("%s: %s %v ms is out of range (0-%d); it is milliseconds, not seconds, so check the unit", who, field, n, maxDelay.Milliseconds())
	}
	return d, nil
}

// reservedHeaders lists the headers an envelope cannot declare. Each maps to
// the clause that says why.
//
// net/http owns Content-Length, Transfer-Encoding and Connection. They
// describe how the response is framed on the wire, not what it says. A
// Content-Length of 999 over a seven-byte body mocks nothing. It is a broken
// reply.
//
// liar owns Liar. It marks a response as the server's own. If a route could
// set it, a faked response could impersonate a real one, and the rule that its
// absence is meaningful would break.
//
// The decoder rejects both groups by name, as envelopeFields does for an
// unknown key. In a config-driven tool, naming the mistake is better than
// dropping it silently.
var reservedHeaders = map[string]string{
	"Content-Length":    "it frames the response rather than describing it",
	"Transfer-Encoding": "it frames the response rather than describing it",
	"Connection":        "it frames the response rather than describing it",
	LiarHeader:          "it marks a response as liar's own rather than the liar file's",
}

// decodeHeaders requires {string: string}, which matches the scalar shape on
// the request side. It rejects an array instead of joining it. Refusing an
// array now leaves room to add the lossless {string: [string]} form later.
// Accepting a guess could never be taken back.
func decodeHeaders(who string, raw json.RawMessage) (http.Header, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("%s: headers must be an object mapping header names to strings, got %s", who, jsonkind.OfRaw(raw))
	}
	headers := http.Header{}
	for k, rawValue := range fields {
		if why, reserved := reservedHeaders[http.CanonicalHeaderKey(k)]; reserved {
			return nil, fmt.Errorf("%s: header %q is set by the server and cannot be declared in an envelope; %s", who, k, why)
		}
		var value string
		if err := json.Unmarshal(rawValue, &value); err != nil {
			return nil, fmt.Errorf("%s: header %q must be a string, got %s", who, k, jsonkind.OfRaw(rawValue))
		}
		headers.Set(k, value)
	}
	return headers, nil
}

// render turns a validated envelope into the exact bytes to write. It does
// all remaining validation before anything reaches the ResponseWriter, so a
// bad body can still become a clean 500 and not a half-written 200. It reads
// the envelope and never modifies it. decodeEnvelope has already resolved the
// Content-Type.
func (s *Server) render(who string, env *envelope) ([]byte, error) {
	// A stream was rendered when it was decoded, chunk by chunk.
	if bodiless(env.Status) || env.Stream != nil {
		// Status 204, 205 and 304 carry no body. Declared headers still
		// apply. For the same reason, no default Content-Type was added.
		return nil, nil
	}

	contentType := env.Headers.Get("Content-Type")

	if isJSON(contentType) {
		// The body is already JSON, because go-jsonnet manifested it.
		// Compacting removes the indentation that the evaluation snippet added.
		var buf bytes.Buffer
		if err := json.Compact(&buf, env.Body); err != nil {
			return nil, fmt.Errorf("%s: encoding body: %v", who, err)
		}
		return buf.Bytes(), nil
	}

	var text string
	if err := json.Unmarshal(env.Body, &text); err != nil {
		return nil, fmt.Errorf("%s: body must be a string for Content-Type %s, got %s", who, contentType, jsonkind.OfRaw(env.Body))
	}
	return []byte(text), nil
}

// bodiless reports whether a status forbids a response body. It has no case
// for 1xx, because decodeStatus rejects 1xx, so none can reach it. It lists
// 205 (Reset Content) with 204 and 304, per RFC 9110 §15.3.6. net/http does
// not enforce this itself. Without this check, a `status: 205` would serve the
// bytes "null" for whatever `body` a route declared.
func bodiless(status int) bool {
	return status == http.StatusNoContent || status == http.StatusNotModified || status == http.StatusResetContent
}
