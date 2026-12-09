package server

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// corsRequest issues one request with the CORS-relevant headers set.
func corsRequest(t *testing.T, s *Server, method, target, origin string, preflightFor string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if preflightFor != "" {
		r.Header.Set("Access-Control-Request-Method", preflightFor)
		r.Header.Set("Access-Control-Request-Headers", "content-type, authorization")
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

// TestPreflightIsAnsweredWhenCORSIsOn checks the preflight case that a plain
// 404 or 405 cannot serve. Without it, a browser app on another origin cannot
// reach any route, because the preflight for a GET-only route gets a 405.
func TestPreflightIsAnsweredWhenCORSIsOn(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{CORS: true})
	w := corsRequest(t, s, "OPTIONS", "/multi", "http://localhost:3000", "POST")

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want the request's own origin echoed", got)
	}
	// /multi declares GET and POST. HEAD is synthesised, and OPTIONS is the
	// request being answered. Nothing else may be advertised. Otherwise the
	// browser sends a request that then gets a 405.
	if got := w.Header().Get("Access-Control-Allow-Methods"); got != "GET, HEAD, OPTIONS, POST" {
		t.Fatalf("Access-Control-Allow-Methods = %q, want %q", got, "GET, HEAD, OPTIONS, POST")
	}
	if got := w.Header().Get("Access-Control-Allow-Headers"); got != "content-type, authorization" {
		t.Fatalf("Access-Control-Allow-Headers = %q, want the requested headers echoed", got)
	}
	if w.Header().Get("Access-Control-Max-Age") == "" {
		t.Fatal("Access-Control-Max-Age is missing, so every request would re-preflight")
	}
	if !strings.Contains(w.Header().Get("Vary"), "Origin") {
		t.Fatalf("Vary = %q, want it to include Origin", w.Header().Get("Vary"))
	}
}

func TestSimpleRequestCarriesTheOriginHeader(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{CORS: true})
	w := corsRequest(t, s, "GET", "/static", "http://localhost:3000", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want the origin echoed", got)
	}
}

func TestRequestWithoutAnOriginGetsWildcard(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{CORS: true})
	w := corsRequest(t, s, "GET", "/static", "", "")
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want * when there is no Origin", got)
	}
}

// TestErrorResponsesAlsoCarryCORSHeaders checks error responses. A browser
// discards the body of a response without CORS headers. A 404 or a verbatim
// Jsonnet 500 would then reach the developer as an opaque network error, at
// the moment when the message matters most.
func TestErrorResponsesAlsoCarryCORSHeaders(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{CORS: true})
	tests := []struct {
		name       string
		method     string
		target     string
		wantStatus int
	}{
		{"404", "GET", "/nope", http.StatusNotFound},
		{"405", "DELETE", "/static", http.StatusMethodNotAllowed},
		{"500 with the verbatim Jsonnet error", "GET", "/boom", http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := corsRequest(t, s, tt.method, tt.target, "http://localhost:3000", "")
			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
				t.Fatalf("Access-Control-Allow-Origin = %q, want it present on an error too", got)
			}
		})
	}
}

// TestCORSAllowsCredentialsOnlyForAnEchoedOrigin checks credentials. The
// browser refuses a page that sends cookies unless the response allows
// credentials. The response must never pair that header with "*".
func TestCORSAllowsCredentialsOnlyForAnEchoedOrigin(t *testing.T) {
	t.Parallel()
	on := newTestServer(t, "envelope.jsonnet", Options{CORS: true})
	off := newTestServer(t, "envelope.jsonnet", Options{})
	tests := []struct {
		name         string
		s            *Server
		method       string
		target       string
		origin       string
		preflightFor string
		want         string
	}{
		{"200", on, "GET", "/static", "http://localhost:3000", "", "true"},
		{"404", on, "GET", "/nope", "http://localhost:3000", "", "true"},
		{"preflight", on, "OPTIONS", "/multi", "http://localhost:3000", "POST", "true"},
		{"no Origin, so *", on, "GET", "/static", "", "", ""},
		{"with CORS off", off, "GET", "/static", "http://localhost:3000", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := corsRequest(t, tt.s, tt.method, tt.target, tt.origin, tt.preflightFor)
			if got := w.Header().Get("Access-Control-Allow-Credentials"); got != tt.want {
				t.Fatalf("Access-Control-Allow-Credentials = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCORSIsOffByDefault(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})

	w := corsRequest(t, s, "GET", "/static", "http://localhost:3000", "")
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want nothing with CORS off", got)
	}

	// With CORS off, an OPTIONS request is for the router file to answer.
	// /multi declares no OPTIONS handler.
	w = corsRequest(t, s, "OPTIONS", "/multi", "http://localhost:3000", "POST")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405 for an undeclared OPTIONS with CORS off", w.Code)
	}
}

// TestCORSExposesTheMarker checks Access-Control-Expose-Headers. The browser
// client most needs to tell the error of liar from the error of the mock, and
// it cannot read a response header unless the header is exposed. So CORS
// handling adds Liar to Access-Control-Expose-Headers on every response, along
// with every header of the response that a page could not otherwise read.
// Liar: preflight tags the 204.
func TestCORSExposesTheMarker(t *testing.T) {
	t.Parallel()
	on := newTestServer(t, "envelope.jsonnet", Options{CORS: true})

	tests := []struct{ name, method, target, want string }{
		{"200", "GET", "/static", "Liar"},
		{"404", "GET", "/nope", "Liar"},
		{"500", "GET", "/boom", "Liar"},
		{"preflight", "OPTIONS", "/multi", "Liar"},
		// Cache-Control is safelisted, Vary is for caches, and a browser never
		// gives Set-Cookie to a page. So none of the three is exposed.
		{"a route's own headers", "GET", "/paged", "Liar, Link, X-Total-Count"},
		{"a route's own headers, on a HEAD", "HEAD", "/paged", "Liar, Link, X-Total-Count"},
		{"a route's header beside the safelisted Cache-Control", "GET", "/headers", "Liar, X-Mock"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			preflightFor := ""
			if tt.method == "OPTIONS" {
				preflightFor = "GET"
			}
			w := corsRequest(t, on, tt.method, tt.target, "http://localhost:3000", preflightFor)
			if got := w.Header().Values("Access-Control-Expose-Headers"); len(got) != 1 || got[0] != tt.want {
				t.Fatalf("Access-Control-Expose-Headers = %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("preflight is tagged", func(t *testing.T) {
		w := corsRequest(t, on, "OPTIONS", "/multi", "http://localhost:3000", "POST")
		if w.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", w.Code)
		}
		if got := w.Header().Get(LiarHeader); got != string(tagPreflight) {
			t.Fatalf("%s = %q, want %q", LiarHeader, got, tagPreflight)
		}
	})

	t.Run("absent with CORS off", func(t *testing.T) {
		off := newTestServer(t, "envelope.jsonnet", Options{})
		w := corsRequest(t, off, "GET", "/static", "http://localhost:3000", "")
		if got := w.Header().Get("Access-Control-Expose-Headers"); got != "" {
			t.Fatalf("Access-Control-Expose-Headers = %q, want nothing with CORS off", got)
		}
	})
}

// TestHEADIsServedByTheGETHandler covers the synthesis of HEAD from GET. It is
// the other behaviour of the same rule as the CORS preflight. net/http strips
// the body, so the route does not need to know about HEAD.
func TestHEADIsServedByTheGETHandler(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "HEAD", "/static", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want the GET handler's own", got)
	}
}

// TestExplicitMethodsAreNotShadowed checks that a route that declares HEAD
// keeps it. The synthesis only fills a gap. It never replaces what the router
// file said.
func TestExplicitMethodsAreNotShadowed(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "HEAD", "/multi", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (GET is declared, so HEAD is servable)", w.Code)
	}
	// A route with no GET gains no HEAD.
	w = do(t, s, "HEAD", "/echo/1", "")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405: /echo/{id} declares only POST", w.Code)
	}
	if got := w.Header().Get("Allow"); got != "POST" {
		t.Fatalf("Allow = %q, want POST alone", got)
	}
}

// TestAllowAdvertisesTheSynthesisedHEAD checks that Allow lists the
// synthesised HEAD. Otherwise a client that reads Allow would not learn that
// the route answers HEAD.
func TestAllowAdvertisesTheSynthesisedHEAD(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	w := do(t, s, "DELETE", "/multi", "")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if got := w.Header().Get("Allow"); got != "GET, HEAD, POST" {
		t.Fatalf("Allow = %q, want %q", got, "GET, HEAD, POST")
	}
}

// TestPreflightDoesNotDuplicateADeclaredOPTIONS checks that a route that
// answers OPTIONS itself is named once in Access-Control-Allow-Methods. The
// name must not appear once for the declaration and again for the preflight.
func TestPreflightDoesNotDuplicateADeclaredOPTIONS(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "methods.jsonnet", Options{CORS: true})
	w := corsRequest(t, s, "OPTIONS", "/explicit-options", "http://localhost:3000", "GET")
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204: %s", w.Code, w.Body.String())
	}
	if got, want := w.Header().Get("Access-Control-Allow-Methods"), "GET, HEAD, OPTIONS"; got != want {
		t.Fatalf("Access-Control-Allow-Methods = %q, want %q (OPTIONS named once)", got, want)
	}
}

// TestOptionsStarIsAnsweredByNetHTTP pins the asterisk-form OPTIONS request
// (RFC 9110 §9.3.7, "OPTIONS * HTTP/1.1"), which a client may send to probe
// server-wide capabilities. The net/http server answers it with an empty 200
// before it calls the Handler. httptest.NewRequest cannot build such a request
// because it rejects "*" as a target. So the test dials the real listener to
// see what goes over the wire.
func TestOptionsStarIsAnsweredByNetHTTP(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "methods.jsonnet", Options{})
	srv := httptest.NewServer(s)
	defer srv.Close()

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("OPTIONS * HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (net/http answers OPTIONS * itself)", resp.StatusCode)
	}
	if got := resp.Header.Get("Liar"); got != "" {
		t.Fatalf("Liar = %q, want none: the router never saw this request", got)
	}
}

// TestCORSAnswersALoopbackOriginOnly checks whom CORS answers. A page on the
// developer's own machine (a dev server on localhost, 127.0.0.1 or ::1) gets
// the headers, and any other site the developer visits does not. Without the
// check, any web page could read every route of a loopback mock. Under
// CORSAny every origin gets them, as a mock on a shared host may need.
func TestCORSAnswersALoopbackOriginOnly(t *testing.T) {
	t.Parallel()
	local := newTestServer(t, "envelope.jsonnet", Options{CORS: true})
	anyOrigin := newTestServer(t, "envelope.jsonnet", Options{CORS: true, CORSAny: true})
	tests := []struct {
		origin    string
		local     bool // answered by default
		anyOrigin bool // answered under CORSAny
	}{
		{"http://localhost:3000", true, true},
		{"http://127.0.0.1:5173", true, true},
		{"http://[::1]:8000", true, true},
		{"https://app.localhost", true, true},
		{"http://LOCALHOST:3000", true, true},
		{"http://127.9.9.9", true, true},
		{"https://evil.example", false, true},
		{"http://localhost.evil.example", false, true},
		{"http://127.0.0.1.nip.io", false, true},
		{"http://[::ffff:192.0.2.1]", false, true},
		// A sandboxed frame or a file: page sends "null". It is no host on
		// this machine that liar can tell, so only CORSAny answers it.
		{"null", false, true},
	}
	for _, tt := range tests {
		for _, c := range []struct {
			name string
			s    *Server
			want bool
		}{{"default", local, tt.local}, {"CORSAny", anyOrigin, tt.anyOrigin}} {
			t.Run(c.name+" "+tt.origin, func(t *testing.T) {
				want := ""
				if c.want {
					want = tt.origin
				}
				w := corsRequest(t, c.s, "GET", "/static", tt.origin, "")
				if w.Code != http.StatusOK {
					t.Fatalf("GET status = %d, want 200 whatever the origin", w.Code)
				}
				if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
					t.Fatalf("GET Access-Control-Allow-Origin = %q, want %q", got, want)
				}
				if got := w.Header().Get("Access-Control-Allow-Credentials"); (got == "true") != c.want {
					t.Fatalf("GET Access-Control-Allow-Credentials = %q, want it only beside an allowed origin", got)
				}
				if !strings.Contains(w.Header().Get("Vary"), "Origin") {
					t.Fatalf("Vary = %q, want Origin: the answer depends on it either way", w.Header().Get("Vary"))
				}

				w = corsRequest(t, c.s, "OPTIONS", "/multi", tt.origin, "POST")
				if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
					t.Fatalf("preflight Access-Control-Allow-Origin = %q, want %q", got, want)
				}
				// An origin that CORS does not answer sends an OPTIONS like
				// any other, which is the router file's business: /multi
				// declares none.
				wantStatus := http.StatusMethodNotAllowed
				if c.want {
					wantStatus = http.StatusNoContent
				}
				if w.Code != wantStatus || (w.Header().Get("Access-Control-Allow-Methods") != "") != c.want {
					t.Fatalf("preflight = %d, Access-Control-Allow-Methods %q, want %d", w.Code, w.Header().Get("Access-Control-Allow-Methods"), wantStatus)
				}
			})
		}
	}
}
