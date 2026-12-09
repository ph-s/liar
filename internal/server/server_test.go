package server

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

var fixtureDir = testutil.RootPath("testdata/routers") + "/"

func newTestServer(t *testing.T, router string, opts Options) *Server {
	t.Helper()
	opts.Eval.RouterPath = fixtureDir + router
	if opts.ErrOut == nil {
		opts.ErrOut = &bytes.Buffer{}
	}
	s := New(opts)
	if err := s.LoadError(); err != nil {
		t.Fatalf("Server load: %v", err)
	}
	return s
}

// newRouteTimeoutServer is newTestServer with routes bounded by timeout and
// the load not bounded at all. Options.Timeout bounds both. A timeout short
// enough to make a slow route fail at once would also fail a load that takes
// longer, which happens while every package's tests run together.
func newRouteTimeoutServer(t *testing.T, router string, opts Options, timeout time.Duration) *Server {
	t.Helper()
	opts.Timeout = 0
	s := newTestServer(t, router, opts)
	s.timeout = timeout
	return s
}

func do(t *testing.T, s *Server, method, target string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestStaticRouteDefaults(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/static", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"ok":true}`; got != want {
		t.Fatalf("body = %s, want %s", got, want)
	}
}

func TestExplicitStatus(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/status", "")
	if w.Code != 418 {
		t.Fatalf("status = %d, want 418", w.Code)
	}
}

func TestExplicitHeaders(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/headers", "")
	if got := w.Header().Get("X-Mock"); got != "yes" {
		t.Fatalf("X-Mock = %q, want yes", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestNonJSONContentTypeServesRawString(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/html", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if got, want := w.Body.String(), "<h1>hi</h1>"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestJSONStringBodyIsAJSONDocument(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/json-string", "")
	if got, want := strings.TrimSpace(w.Body.String()), `"hi"`; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestNoContentHasNoBody(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/no-content", "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "" {
		t.Fatalf("Content-Type = %q, want none", ct)
	}
}

func TestNullBodyIsLegal(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/null-body", "")
	if got, want := strings.TrimSpace(w.Body.String()), "null"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

// TestNotFoundNamesTheNearestPatterns checks the body of a 404. The body is
// Problem Details, and its detail is the error text. It also lists the patterns
// nearest the path, closest first. The list is empty, not absent, when nothing
// is close. The tests of internal/router cover the measure. This test pins the
// shape of the body.
func TestNotFoundNamesTheNearestPatterns(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "nearest.jsonnet", Options{})
	tests := []struct {
		name   string
		method string
		target string
		want   string // the whole body
	}{
		{"a prefix the mock does not serve", "GET", "/api/users",
			`{"detail":"no route matches GET /api/users","nearest":["/users","/users/me","/users/{id}"],"status":404,"title":"Not Found","type":"about:blank"}`},
		{"a misspelt segment", "GET", "/helth",
			`{"detail":"no route matches GET /helth","nearest":["/health"],"status":404,"title":"Not Found","type":"about:blank"}`},
		{"any method, since matching is path-first", "DELETE", "/order",
			`{"detail":"no route matches DELETE /order","nearest":["/orders"],"status":404,"title":"Not Found","type":"about:blank"}`},
		{"the query is not part of it", "GET", "/helth?x=1",
			`{"detail":"no route matches GET /helth","nearest":["/health"],"status":404,"title":"Not Found","type":"about:blank"}`},
		{"nothing is close", "GET", "/nope",
			`{"detail":"no route matches GET /nope","nearest":[],"status":404,"title":"Not Found","type":"about:blank"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, s, tt.method, tt.target, "")
			if w.Code != http.StatusNotFound || w.Header().Get(LiarHeader) != string(tagNotFound) {
				t.Fatalf("status %d marker %q, want 404 %q", w.Code, w.Header().Get(LiarHeader), tagNotFound)
			}
			if got := w.Body.String(); got != tt.want {
				t.Errorf("body = %s\nwant   %s", got, tt.want)
			}
		})
	}
}

// TestMethodNotAllowedBodyHasNoNearest checks that a 405 has no nearest list. A
// 405 already names the pattern that the path matched and the methods it
// allows. It names that pattern, not /users/{id}, which does declare DELETE,
// because lookup matches the path first.
func TestMethodNotAllowedBodyHasNoNearest(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "nearest.jsonnet", Options{})
	w := do(t, s, "DELETE", "/users/me", "")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if got, want := w.Body.String(), `{"detail":"route /users/me does not allow DELETE (allowed: GET, HEAD)","status":405,"title":"Method Not Allowed","type":"about:blank"}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "DELETE", "/multi", "")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	// HEAD is synthesised from GET and advertised with it.
	if got, want := w.Header().Get("Allow"), "GET, HEAD, POST"; got != want {
		t.Fatalf("Allow = %q, want %q", got, want)
	}
}

func TestRequestBodyJSONParsed(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	r := httptest.NewRequest("POST", "/multi", strings.NewReader(`{"n":1}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201", w.Code)
	}
	if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"n":1}`; got != want {
		t.Fatalf("body = %s, want %s", got, want)
	}
}

func TestMalformedRequestBodyIs400(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	r := httptest.NewRequest("POST", "/multi", strings.NewReader(`{not valid`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestQueryAndHeadersReachTheRoute(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	r := httptest.NewRequest("POST", "/echo/7?a=1&a=2", strings.NewReader(`{"x":true}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Add("Accept", "text/plain")
	r.Header.Add("Accept", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	want := `{
		"method":"POST","id":"7",
		"query":{"a":"1"},
		"queryAll":{"a":["1","2"]},
		"contentType":"application/json",
		"accept":["text/plain","application/json"],
		"payload":{"x":true}
	}`
	if got, wantJSON := testutil.CanonicalJSON(t, w.Body.Bytes()), testutil.CanonicalJSON(t, []byte(want)); got != wantJSON {
		t.Fatalf("body = %s, want %s", got, wantJSON)
	}
}

// TestHostReachesTheRoute checks req.host and req.authority. req.host is the
// name the client used, whatever port or case it came with. req.authority is
// the Host header as sent, lowercased, with the port and brackets kept. So a
// route can link back to a mock on any port.
func TestHostReachesTheRoute(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	tests := []struct {
		host          string
		want          string
		wantAuthority string
	}{
		{"api.example.com", "api.example.com", "api.example.com"},
		{"Api.Example.COM:8443", "api.example.com", "api.example.com:8443"},
		{"127.0.0.1:8080", "127.0.0.1", "127.0.0.1:8080"},
		{"localhost:08080", "localhost", "localhost:08080"},
		{"[::1]:8080", "::1", "[::1]:8080"},
		{"[::1]", "::1", "[::1]"},
		{"[FE80::1%25ETH0]:8080", "fe80::1%25eth0", "[fe80::1%25eth0]:8080"},
		{"", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			for target, want := range map[string]string{"/request-host": tt.want, "/request-authority": tt.wantAuthority} {
				r := httptest.NewRequest("GET", target, nil)
				r.Host = tt.host
				w := httptest.NewRecorder()
				s.ServeHTTP(w, r)
				if w.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
				}
				if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), fmt.Sprintf("%q", want); got != want {
					t.Errorf("GET %s: %s, want %s", target, got, want)
				}
			}
		})
	}
}

// TestLinkFieldsAndCookiesReachTheRoute checks the fields that an absolute link
// back to the mock is built from, and the cookies. target keeps the path
// escaped as sent. The first cookie of a name wins.
func TestLinkFieldsAndCookiesReachTheRoute(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	tests := []struct {
		name   string
		target string
		tls    bool
		cookie []string
		want   string
	}{
		{"plain", "/request-link/7", false, nil,
			`{"scheme":"http","target":"/request-link/7","route":"/request-link/{id}","cookies":{}}`},
		{"tls", "/request-link/7", true, nil,
			`{"scheme":"https","target":"/request-link/7","route":"/request-link/{id}","cookies":{}}`},
		{"escaped path and query", "/request-link/a%2Fb?x=1&x=2", false, nil,
			`{"scheme":"http","target":"/request-link/a%2Fb?x=1&x=2","route":"/request-link/{id}","cookies":{}}`},
		{"cookies, first wins across headers", "/request-link/7", false, []string{"a=1; b=2", "a=3"},
			`{"scheme":"http","target":"/request-link/7","route":"/request-link/{id}","cookies":{"a":"1","b":"2"}}`},
		{"a malformed cookie is dropped", "/request-link/7", false, []string{"ok=1; bad name=2"},
			`{"scheme":"http","target":"/request-link/7","route":"/request-link/{id}","cookies":{"ok":"1"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", tt.target, nil)
			if tt.tls {
				r.TLS = &tls.ConnectionState{}
			}
			for _, c := range tt.cookie {
				r.Header.Add("Cookie", c)
			}
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
			if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), testutil.CanonicalJSON(t, []byte(tt.want)); got != want {
				t.Errorf("body = %s, want %s", got, want)
			}
		})
	}
}

func TestRuntimeErrorIs500Verbatim(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/boom", "")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(w.Body.String(), "kaboom") {
		t.Fatalf("body = %q, want it to contain the Jsonnet error", w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain", ct)
	}
}

// TestBadEnvelopeCases pins the message, not only the 500. Several cases exist
// because the status alone was never the bug. A route that resolved to null
// already returned 500, but the advice in the message described exactly what
// the author had just done.
func TestBadEnvelopeCases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		path    string
		wantMsg string // substring of the response body
	}{
		{"non-string body under a non-JSON content type", "/bad-html", "body must be a string for Content-Type"},
		{"status out of range", "/bad-status", "out of range (200-599)"},
		{"status not a number", "/bad-status-type", "status must be a number"},
		{"header value not a string", "/bad-headers", `header "X-Multi" must be a string`},
		{"missing body", "/no-body", "envelope has no body"},
		{"unknown envelope field", "/unknown-field", "unknown envelope field(s) bodyy"},
		{"route does not resolve to an envelope object", "/not-an-envelope", "must resolve to an envelope object"},
		{"route resolves to null", "/null-envelope", "must resolve to an envelope object {status, headers, body}, got null"},
		{"an informational status cannot be served", "/informational", "a 1xx status cannot be returned by a route"},
		{"a transport header cannot be declared", "/bad-content-length", `header "Content-Length" is set by the server`},
		{"the Liar marker cannot be declared", "/declares-marker", `header "Liar" is set by the server`},
		{"a negative delay", "/bad-delay", "delay -1 ms is out of range"},
		{"a delay that is not a number", "/bad-delay-type", "delay must be a number of milliseconds"},
		{"a delay past the cap", "/delay-too-long", "delay 300001 ms is out of range"},
	}
	s := newTestServer(t, "envelope.jsonnet", Options{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, s, "GET", tt.path, "")
			if w.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tt.wantMsg) {
				t.Fatalf("body = %q, want substring %q", w.Body.String(), tt.wantMsg)
			}
		})
	}
}

// TestPathParamHoldsAnEncodedSlash checks that %2F stays inside one parameter.
// Matching splits the escaped path and decodes each segment afterwards. So %2F
// does not split the path into two segments and cause a 404.
func TestPathParamHoldsAnEncodedSlash(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	tests := []struct {
		name   string
		target string
		wantID string
	}{
		{"an encoded slash stays inside the parameter", "/escaped/a%2Fb", "a/b"},
		{"an encoded space is decoded", "/escaped/hello%20world", "hello world"},
		{"a plus is a literal plus in a path, not a space", "/escaped/a+b", "a+b"},
		{"an encoded percent survives", "/escaped/100%25", "100%"},
		{"an ordinary segment is unaffected", "/escaped/plain", "plain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, s, "GET", tt.target, "")
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
			want := testutil.CanonicalJSON(t, []byte(`{"id":`+strconv.Quote(tt.wantID)+`}`))
			if got := testutil.CanonicalJSON(t, w.Body.Bytes()); got != want {
				t.Fatalf("body = %s, want %s", got, want)
			}
		})
	}
}

// TestNonUTF8BodyIs400 checks that a body that is not UTF-8 gets a 400. A
// Jsonnet string is Unicode text. Every path to one runs through json.Marshal,
// which substitutes U+FFFD instead of failing. So an unchecked binary body
// reached the router file corrupted, and nothing reported it.
func TestNonUTF8BodyIs400(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	for _, contentType := range []string{"application/octet-stream", "application/json"} {
		t.Run(contentType, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/echo/1", bytes.NewReader([]byte{0xff, 0xfe, 0xfd}))
			r.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), "not valid UTF-8") {
				t.Fatalf("body = %q, want it to name the encoding", w.Body.String())
			}
		})
	}
}

func TestIsJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		contentType string
		want        bool
	}{
		{"application/json", true},
		{"Application/JSON; charset=utf-8", true},
		{"text/json; charset=utf-8", true},
		{"application/problem+json", true},
		{"application/vnd.custom", false},
		{"text/html", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isJSON(tt.contentType); got != tt.want {
			t.Errorf("isJSON(%q) = %v, want %v", tt.contentType, got, tt.want)
		}
	}
}

func TestTrailingSlashIsIgnored(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "GET", "/static/", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: one trailing slash is ignored", w.Code)
	}
}

func TestEvalOptionsReachTheVM(t *testing.T) {
	t.Parallel()
	// extvar.jsonnet reads an ExtVar. The server passes eval.Options through
	// unchanged and does not reinvent it.
	s := newTestServer(t, "extvar.jsonnet", Options{Eval: eval.Options{ExtVars: map[string]string{"env": "prod"}}})
	w := do(t, s, "GET", "/config", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"env":"prod"`) {
		t.Fatalf("status = %d body = %s, want 200 with env prod", w.Code, w.Body.String())
	}
}

// TestEveryStandardMethodReachesItsHandler checks that a route may declare any
// of the ten methods that RFC 9110 and RFC 9112 name. The server dispatches
// each one like any other, with no allowlist. The body-echo table below leaves
// out HEAD, because HEAD has no response body to inspect.
func TestEveryStandardMethodReachesItsHandler(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "methods.jsonnet", Options{})
	for _, method := range []string{
		"CONNECT", "DELETE", "GET", "OPTIONS", "PATCH", "POST", "PUT", "QUERY", "TRACE",
	} {
		t.Run(method, func(t *testing.T) {
			r := httptest.NewRequest(method, "/any", strings.NewReader(`{"a":1}`))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
			want := `{"method":"` + method + `","body":{"a":1}}`
			if got, wantJSON := testutil.CanonicalJSON(t, w.Body.Bytes()), testutil.CanonicalJSON(t, []byte(want)); got != wantJSON {
				t.Fatalf("body = %s, want %s", got, wantJSON)
			}
		})
	}

	// HEAD is synthesised from GET. net/http strips the body, so only the
	// status and Content-Type can be checked.
	w := do(t, s, "HEAD", "/any", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
}

// TestUnknownMethodIs405WithFullAllow checks that an extension method that the
// route never declared gets a 405. The Allow header lists every method that the
// route does answer, including HEAD.
func TestUnknownMethodIs405WithFullAllow(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "methods.jsonnet", Options{})
	w := do(t, s, "PROPFIND", "/any", "")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405: %s", w.Code, w.Body.String())
	}
	want := "CONNECT, DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT, QUERY, TRACE"
	if got := w.Header().Get("Allow"); got != want {
		t.Fatalf("Allow = %q, want %q", got, want)
	}
}

// TestQueryIsAMethodOfItsOwn checks that QUERY reaches its route as a method of
// its own. QUERY is a GET with a body. The server reads the body, and counts and
// logs the request as QUERY. It is not GET, so a route that declares only QUERY
// answers neither a GET nor a HEAD, and its Allow header says so.
func TestQueryIsAMethodOfItsOwn(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	s := newTestServer(t, "methods.jsonnet", Options{ErrOut: &log})
	allow := map[string]string{"Allow": "QUERY"}
	runSteps(t, s, []step{
		{name: "first", method: "QUERY", target: "/search", body: `{"q":"a"}`, wantStatus: 200,
			wantBody: `{"body":{"q":"a"},"count":{"server":1,"route":1,"method":1}}`},
		{name: "second", method: "QUERY", target: "/search", body: `{"q":"b"}`, wantStatus: 200,
			wantBody: `{"body":{"q":"b"},"count":{"server":2,"route":2,"method":2}}`},
		{name: "no HEAD from QUERY", method: "HEAD", target: "/search", wantStatus: 405, wantHeader: allow, wantContains: []string{"does not allow HEAD"}},
		{name: "no GET either", method: "GET", target: "/search", wantStatus: 405, wantHeader: allow, wantContains: []string{"does not allow GET"}},
	})
	if !strings.Contains(log.String(), "QUERY /search 200 ") {
		t.Errorf("log lacks a QUERY /search 200 line:\n%s", log.String())
	}
}

// TestSuccessfulCONNECTIsUnframed checks the framing of a response to CONNECT.
// A 2xx to an origin-form CONNECT makes the connection a tunnel. RFC 9110
// section 9.3.6 forbids Content-Length and Transfer-Encoding on it. What the
// route wrote follows the header as the first bytes of the tunnel. Any other
// answer to CONNECT is an ordinary response and is framed as one. The test
// reads the bytes off the wire, because net/http frames the response after the
// handler has returned.
func TestSuccessfulCONNECTIsUnframed(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(newTestServer(t, "methods.jsonnet", Options{}))
	t.Cleanup(srv.Close)
	tests := []struct {
		name, target string
		wantStatus   string
		wantFramed   bool
	}{
		{"a 2xx", "/any", "HTTP/1.1 200 OK", false},
		{"a 404", "/nope/x", "HTTP/1.1 404 Not Found", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: mock.test\r\n\r\n", tt.target); err != nil {
				t.Fatal(err)
			}
			// A tunnel ends when the server closes it. liar closes it after the
			// route's bytes are written.
			raw, err := io.ReadAll(conn)
			if err != nil {
				t.Fatal(err)
			}
			head, body, ok := strings.Cut(string(raw), "\r\n\r\n")
			if !ok {
				t.Fatalf("no end of the header in %q", raw)
			}
			lines := strings.Split(head, "\r\n")
			if lines[0] != tt.wantStatus {
				t.Fatalf("status line %q, want %q", lines[0], tt.wantStatus)
			}
			framed := false
			for _, l := range lines[1:] {
				name, _, _ := strings.Cut(l, ":")
				if http.CanonicalHeaderKey(name) == "Content-Length" || http.CanonicalHeaderKey(name) == "Transfer-Encoding" {
					framed = true
				}
			}
			if framed != tt.wantFramed {
				t.Fatalf("framed %v, want %v:\n%s", framed, tt.wantFramed, head)
			}
			if !tt.wantFramed && !strings.Contains(body, `"method":"CONNECT"`) {
				t.Errorf("the tunnel's first bytes are %q, want the route's body", body)
			}
		})
	}
}

// TestAuthorityFormCONNECTIsNotFound pins the documented limit on CONNECT
// support. The standard proxy form, "CONNECT host:port", carries no path.
// url.ParseRequestURI leaves req.URL.Path empty for it (see request.go in
// net/http), so it can never match a pattern. liar is not a proxy and does not
// invent a rule for it. The answer is a plain 404, the same as for any other
// path that no route declares.
func TestAuthorityFormCONNECTIsNotFound(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "methods.jsonnet", Options{})
	r := httptest.NewRequest("CONNECT", "/", nil)
	r.URL = &url.URL{Host: "example.com:443"} // authority form: Path is empty, as on the wire
	r.RequestURI = "example.com:443"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Liar"); got != "not-found" {
		t.Fatalf("Liar = %q, want not-found", got)
	}
}
