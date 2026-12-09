package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/ph-s/liar/internal/eval"
)

// buildRequest completes req from r. match has already started req with the
// route and its path params. The result is the request object that a dynamic
// route receives. Query and headers are scalar, and the first value wins.
// queryAll and headersAll keep every value. If readBody is false, the body
// stays in r for a static proxy route to forward, and req.body is null.
func (s *Server) buildRequest(r *http.Request, req *eval.Request, readBody bool) error {
	queryAll := map[string][]string(r.URL.Query())
	headersAll := map[string][]string(r.Header)

	var body any
	if readBody {
		var err error
		if body, err = s.readBody(r); err != nil {
			return err
		}
	}

	req.Method = r.Method
	req.Host = requestHost(r.Host)
	// Lowercasing the whole value changes only the name, because a port is
	// digits.
	req.Authority = strings.ToLower(r.Host)
	req.Scheme = requestScheme(r)
	req.Target = r.URL.RequestURI()
	req.Query = firstValues(queryAll)
	req.QueryAll = queryAll
	req.Headers = firstValues(headersAll)
	req.HeadersAll = headersAll
	req.Cookies = firstCookies(r)
	req.Body = body
	return nil
}

// readBody decodes the request body. An absent body is null. A JSON content
// type is parsed. Any other body reaches the route as a plain string. A JSON
// body that does not parse is the client's mistake, so it gets a 400 that
// names the parse error. It is never reported as the router's config error.
//
// If the request has a capture, the capture receives the raw bytes for -v.
// These are the bytes the client sent, before the JSON parse. The capture is
// set as soon as ReadAll returns, so a body that then fails validation (a 400
// or a 413) still shows up in the verbose log.
func (s *Server) readBody(r *http.Request) (any, error) {
	capture := captureOf(r.Context())
	if r.Body == nil {
		if capture != nil {
			capture.RequestBodyRead = true
		}
		return nil, nil
	}
	raw, err := io.ReadAll(s.capped(r.Body))
	if err != nil {
		return nil, &badRequestError{msg: fmt.Sprintf("reading request body: %v", err)}
	}
	// Put the body back for a proxy route. A proxy route forwards the body
	// after the route is evaluated, which is after this read.
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if capture != nil {
		capture.recordRequestBody(raw, s.opts.MaxBody)
	}
	if s.opts.MaxBody > 0 && int64(len(raw)) > s.opts.MaxBody {
		return nil, &requestTooLargeError{limit: s.opts.MaxBody}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	// This check runs for both content types, before either branch. A Jsonnet
	// string is Unicode text, and every route eventually reaches one through
	// json.Marshal. json.Marshal substitutes U+FFFD for an invalid byte and
	// does not fail. Without this check, a binary upload arrived at the router
	// file quietly corrupted, and nothing reported it. encoding/json
	// substitutes the same way, so the JSON path needs the check too.
	if !utf8.Valid(raw) {
		return nil, &badRequestError{msg: "request body is not valid UTF-8; a Jsonnet string is Unicode text, so binary bodies cannot be represented"}
	}
	if !isJSON(r.Header.Get("Content-Type")) {
		return string(raw), nil
	}
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, &badRequestError{msg: fmt.Sprintf("request body is not valid JSON: %v", err)}
	}
	return body, nil
}

// capped bounds a request body at MaxBody plus one byte, which shows that the
// body was over the limit.
//
// It uses io.LimitReader and not http.MaxBytesReader. MaxBytesReader needs the
// real ResponseWriter to send net/http's "request too large" hint. But observe
// has already wrapped w in *recorder, which embeds the ResponseWriter
// interface. That unexported method is not promoted, so the hint never fires.
// Reading one byte past the limit and checking the length gives the identical
// memory bound, with no plumbing through buildRequest.
func (s *Server) capped(body io.Reader) io.Reader {
	if s.opts.MaxBody > 0 {
		return io.LimitReader(body, s.opts.MaxBody+1)
	}
	return body
}

// readUnroutedBody reads into the capture the body of a request that no route
// will run for. Such a request is a 404, a 405, a CORS preflight, or any
// request while the router fails to load. -v and the tap then show what was
// sent, which matters most on a response like that. Without a capture, nobody
// can see the body, so it reads nothing.
//
// It never changes the response. The path and the method decided the response
// before the body was looked at. On a matched route, some bodies would get a
// 400 (not JSON, not UTF-8) or a 413. Here the body is only recorded, never
// parsed or judged. With no route, there is nothing the body would reach, and
// a 400 in place of the 404 would hide the mistake that matters behind one
// that does not. This also keeps a response from depending on whether -v or
// the tap is on. The read stops one byte past MaxBody, as it does for a
// matched route. The capture keeps only its own cap's worth of the body and
// records that the body went past MaxBody.
func (s *Server) readUnroutedBody(r *http.Request) {
	c := captureOf(r.Context())
	if c == nil {
		return
	}
	if r.Body == nil {
		c.RequestBodyRead = true
		return
	}
	c.readRequestBody(s.capped(r.Body), s.opts.MaxBody)
}

// firstValues reduces a multi-value map to its scalar form. http.Header keys
// are already in canonical MIME form, which is what the request object
// promises.
func firstValues(m map[string][]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	return out
}

// requestHost returns r.Host as req.host gives it: lowercased, and without a
// port or the brackets of an IPv6 address.
func requestHost(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
}

// requestScheme returns the scheme of the connection the request arrived on.
// It does not consult X-Forwarded-Proto. liar is what the client connected to,
// and a route behind a proxy of its own can read the header itself.
func requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// firstCookies returns the Cookie headers as req.cookies gives them, where the
// first value wins. net/http's parser drops a malformed cookie, so it is
// absent.
func firstCookies(r *http.Request) map[string]string {
	out := map[string]string{}
	for _, c := range r.Cookies() {
		if _, ok := out[c.Name]; !ok {
			out[c.Name] = c.Value
		}
	}
	return out
}
