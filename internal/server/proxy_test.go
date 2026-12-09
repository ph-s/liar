package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// seen holds what the upstream reports about the request it received.
type seen struct {
	Method    string `json:"method"`
	Path      string `json:"path"`
	Query     string `json:"query"`
	Host      string `json:"host"`
	Body      string `json:"body"`
	Forwarded string `json:"forwarded"`
}

// echoUpstream answers every request with a description of what it received,
// and adds CORS headers, as a dev server would. If the request asks to upgrade,
// echoUpstream switches protocols and then echoes bytes back, as a WebSocket
// would.
func echoUpstream(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Upgrade") == "echo" {
		conn, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
		_ = brw.Flush()
		_, _ = io.Copy(conn, brw)
		return
	}
	body, _ := io.ReadAll(r.Body)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Upstream", "yes")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTeapot)
	_ = json.NewEncoder(w).Encode(seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Host, string(body), r.Header.Get("X-Forwarded-Host")})
}

// lockedBuffer is a log buffer that is safe to read while the server is still
// writing to it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// downURL returns a URL that nothing listens on.
func downURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "http://" + addr
}

func newProxyServer(t *testing.T, upstream string, opts Options) *Server {
	t.Helper()
	opts.Eval = eval.Options{ExtVars: map[string]string{"upstream": upstream, "down": downURL(t)}}
	return newTestServer(t, "proxy.jsonnet", opts)
}

// upstreams returns the upstreams that each proxy case runs against. One is a
// plain http server. The other serves https with a certificate that nobody
// trusts, like the generated certificate of a dev server.
func upstreams(t *testing.T) map[string]*httptest.Server {
	t.Helper()
	plain := httptest.NewServer(http.HandlerFunc(echoUpstream))
	selfSigned := httptest.NewTLSServer(http.HandlerFunc(echoUpstream))
	t.Cleanup(plain.Close)
	t.Cleanup(selfSigned.Close)
	return map[string]*httptest.Server{"http": plain, "https, self-signed": selfSigned}
}

func TestProxyForwardsToTheUpstream(t *testing.T) {
	t.Parallel()
	for kind, up := range upstreams(t) {
		t.Run(kind, func(t *testing.T) {
			s := newProxyServer(t, up.URL, Options{CORS: true})
			upHost := strings.TrimPrefix(strings.TrimPrefix(up.URL, "http://"), "https://")
			tests := []struct {
				name, method, target, body string
				want                       seen
			}{
				{"path and query kept", "GET", "/app/src/main.ts?v=1", "",
					seen{Method: "GET", Path: "/app/src/main.ts", Query: "v=1", Host: upHost, Forwarded: "example.com"}},
				{"a body forwarded as it arrives", "POST", "/app/api", `{"a":1}`,
					seen{Method: "POST", Path: "/app/api", Host: upHost, Body: `{"a":1}`, Forwarded: "example.com"}},
				{"joined onto the upstream's own path and query", "GET", "/based/x?y=2", "",
					seen{Method: "GET", Path: "/prefix/based/x", Query: "fixed=1&y=2", Host: upHost, Forwarded: "example.com"}},
				{"chosen by a dynamic route", "GET", "/dynamic", "",
					seen{Method: "GET", Path: "/dynamic", Host: upHost, Forwarded: "example.com"}},
			}
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					r := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
					r.Header.Set("Origin", "http://localhost:3000")
					if tt.body != "" {
						r.Header.Set("Content-Type", "application/json")
					}
					w := httptest.NewRecorder()
					s.ServeHTTP(w, r)

					if w.Code != http.StatusTeapot {
						t.Fatalf("status = %d, want the upstream's 418: %s", w.Code, w.Body.String())
					}
					var got seen
					if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
						t.Fatalf("body %q: %v", w.Body.String(), err)
					}
					if got != tt.want {
						t.Errorf("upstream saw %+v, want %+v", got, tt.want)
					}
					if w.Header().Get(LiarHeader) != string(tagProxied) {
						t.Errorf("%s = %q, want %q", LiarHeader, w.Header().Get(LiarHeader), tagProxied)
					}
					if w.Header().Get("X-Upstream") != "yes" {
						t.Error("the upstream's own headers were not passed on")
					}
					// A page must be able to read the headers of the upstream as it
					// reads those of the mock.
					if got := w.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(got, "X-Upstream") {
						t.Errorf("Access-Control-Expose-Headers = %q, want it to name X-Upstream", got)
					}
					// liar drops the "*" of the upstream and keeps its own echo.
					// Two values would make a browser refuse the response.
					if got := w.Header().Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != "http://localhost:3000" {
						t.Errorf("Access-Control-Allow-Origin = %q, want liar's echo alone", got)
					}
				})
			}
		})
	}
}

// TestProxyKeepsUpstreamCORSWithoutCORS checks that with CORS off, liar adds no
// CORS headers. The CORS headers of the upstream are the only ones, and they
// pass through.
func TestProxyKeepsUpstreamCORSWithoutCORS(t *testing.T) {
	t.Parallel()
	up := httptest.NewServer(http.HandlerFunc(echoUpstream))
	defer up.Close()
	s := newProxyServer(t, up.URL, Options{})
	w := do(t, s, "GET", "/app/x", "")
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want the upstream's *", got)
	}
}

// TestProxyLeavesMockedRoutesAlone checks two cases. A more specific route that
// the router file declares answers for itself. A dynamic route can decide, per
// request, not to forward.
func TestProxyLeavesMockedRoutesAlone(t *testing.T) {
	t.Parallel()
	up := httptest.NewServer(http.HandlerFunc(echoUpstream))
	defer up.Close()
	s := newProxyServer(t, up.URL, Options{})
	for _, target := range []string{"/mocked", "/dynamic?mock"} {
		w := do(t, s, "GET", target, "")
		if w.Code != http.StatusOK || testutil.CanonicalJSON(t, w.Body.Bytes()) != `{"from":"mock"}` {
			t.Errorf("GET %s = %d %s, want the mock's own answer", target, w.Code, w.Body.String())
		}
		if w.Header().Get(LiarHeader) != "" {
			t.Errorf("GET %s carries %s = %q, want none: the liar file answered", target, LiarHeader, w.Header().Get(LiarHeader))
		}
	}
}

// TestClientLocation checks that a redirect to the origin of the upstream is
// rewritten to send the client back to the mock. A relative Location, or a
// Location on another host, stays as the upstream wrote it.
func TestClientLocation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, upstream, loc, target, want string
	}{
		{"the upstream's own origin", "http://up:5173", "http://up:5173/login?next=%2F", "http://mock.test:8080/app/x", "http://mock.test:8080/login?next=%2F"},
		{"over https to the mock", "http://up:5173", "http://up:5173/login", "https://mock.test/app/x", "https://mock.test/login"},
		{"an https upstream", "https://up", "https://up/login", "http://localhost:8080/app/x", "http://localhost:8080/login"},
		{"a default port spelled out", "http://up", "http://up:80/login", "http://localhost:8080/app/x", "http://localhost:8080/login"},
		{"the host in another case", "http://up:5173", "http://UP:5173/login", "http://localhost:8080/app/x", "http://localhost:8080/login"},
		{"the path kept as the upstream wrote it", "http://up/prefix", "http://up/prefix/next", "http://localhost:8080/based/x", "http://localhost:8080/prefix/next"},
		{"relative", "http://up:5173", "/login", "http://localhost:8080/app/x", "/login"},
		{"another host", "http://up:5173", "https://accounts.example.com/oauth", "http://localhost:8080/app/x", "https://accounts.example.com/oauth"},
		{"the upstream's host on another port", "http://up:5173", "http://up:5174/login", "http://localhost:8080/app/x", "http://up:5174/login"},
		{"the upstream's host on another scheme", "http://up", "https://up/login", "http://localhost:8080/app/x", "https://up/login"},
		{"unparseable", "http://up", "http://up/%zz", "http://localhost:8080/app/x", "http://up/%zz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream, err := url.Parse(tt.upstream)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("GET", tt.target, nil)
			if got := clientLocation(tt.loc, upstream, r); got != tt.want {
				t.Errorf("clientLocation(%q) = %q, want %q", tt.loc, got, tt.want)
			}
		})
	}
}

// TestProxyRewritesTheUpstreamsRedirect checks that the rewrite reaches the
// client through a real proxy route, for both kinds of upstream.
func TestProxyRewritesTheUpstreamsRedirect(t *testing.T) {
	t.Parallel()
	var self string
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, self+"/login", http.StatusFound)
	}))
	defer redirect.Close()
	redirectTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://"+r.Host+"/login", http.StatusFound)
	}))
	defer redirectTLS.Close()
	self = redirect.URL

	for kind, up := range map[string]*httptest.Server{"http": redirect, "https, self-signed": redirectTLS} {
		t.Run(kind, func(t *testing.T) {
			s := newProxyServer(t, up.URL, Options{})
			r := httptest.NewRequest("GET", "http://mock.test:8080/app/account", nil)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusFound {
				t.Fatalf("status = %d, want the upstream's 302: %s", w.Code, w.Body.String())
			}
			if got, want := w.Header().Get("Location"), "http://mock.test:8080/login"; got != want {
				t.Errorf("Location = %q, want %q", got, want)
			}
		})
	}
}

func TestProxyUpstreamDownIsABadGateway(t *testing.T) {
	t.Parallel()
	up := httptest.NewServer(http.HandlerFunc(echoUpstream))
	defer up.Close()
	s := newProxyServer(t, up.URL, Options{})
	w := do(t, s, "GET", "/down", "")
	if w.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502: %s", w.Code, w.Body.String())
	}
	if w.Header().Get(LiarHeader) != string(tagBadGateway) {
		t.Errorf("%s = %q, want %q", LiarHeader, w.Header().Get(LiarHeader), tagBadGateway)
	}
	if !strings.Contains(w.Body.String(), "route GET /down: proxy to http://127.0.0.1:") {
		t.Errorf("body = %s, want it to name the route and the upstream", w.Body.String())
	}
}

func TestProxyEnvelopeErrors(t *testing.T) {
	t.Parallel()
	s := newProxyServer(t, "http://127.0.0.1:1", Options{})
	tests := []struct{ target, want string }{
		{"/bad/with-body", "route GET /bad/with-body: an envelope with proxy has no other field, since the upstream answers with its own status, headers and body; remove body"},
		{"/bad/relative", `route GET /bad/relative: proxy must be an absolute http or https URL such as http://localhost:5173, got "/elsewhere"`},
		{"/bad/ftp", `route GET /bad/ftp: proxy must be an absolute http or https URL such as http://localhost:5173, got "ftp://example.com"`},
		{"/bad/number", "route GET /bad/number: proxy must be a URL string, got number"},
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			w := do(t, s, "GET", tt.target, "")
			if w.Code != http.StatusInternalServerError || w.Header().Get(LiarHeader) != string(tagConfigError) {
				t.Fatalf("status = %d, %s = %q, want a config error", w.Code, LiarHeader, w.Header().Get(LiarHeader))
			}
			if w.Body.String() != tt.want {
				t.Errorf("body = %q\nwant   %q", w.Body.String(), tt.want)
			}
		})
	}
}

// TestProxyPassesAnUpgradeThrough checks upgrades. The live reload of a dev
// server runs over a WebSocket, so an upgrade has to pass through. The log has
// to show a 101, not a client that went away. It checks the same with CORS on,
// which is the default for liar serve, where the response writer is wrapped once more.
func TestProxyPassesAnUpgradeThrough(t *testing.T) {
	tests := []struct {
		name string
		cors bool
	}{
		{"CORS off", false},
		{"CORS on", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(echoUpstream))
			defer up.Close()
			log := &lockedBuffer{}
			s := newProxyServer(t, up.URL, Options{CORS: tt.cors, ErrOut: log})
			front := httptest.NewServer(s)
			defer front.Close()

			conn, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			_, _ = io.WriteString(conn, "GET /ws HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
			br := bufio.NewReader(conn)
			resp, err := http.ReadResponse(br, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("status = %d, want 101", resp.StatusCode)
			}
			if resp.Header.Get(LiarHeader) != string(tagProxied) {
				t.Errorf("%s = %q, want %q", LiarHeader, resp.Header.Get(LiarHeader), tagProxied)
			}
			_, _ = io.WriteString(conn, "ping")
			got := make([]byte, 4)
			if _, err := io.ReadFull(br, got); err != nil || string(got) != "ping" {
				t.Fatalf("echo = %q, %v; want ping back through the tunnel", got, err)
			}
			_ = conn.Close()

			testutil.WaitFor(t, func() bool { return strings.Contains(log.String(), "GET /ws 101") }, 5*time.Second,
				func() string { return fmt.Sprintf("log = %q, want the upgrade logged as a 101", log.String()) })
			if !strings.Contains(log.String(), "[liar:proxied]") {
				t.Errorf("log = %q, want the proxied marker", log.String())
			}
		})
	}
}

// digestUpstream answers with the size and the SHA-256 of the body it received.
// A test can then compare a binary body without the upstream echoing it.
func digestUpstream(w http.ResponseWriter, r *http.Request) {
	h := sha256.New()
	n, _ := io.Copy(h, r.Body)
	_ = json.NewEncoder(w).Encode(map[string]any{"bytes": n, "sha256": hex.EncodeToString(h.Sum(nil))})
}

// TestStaticProxyStreamsTheBody checks that a static proxy route forwards a
// body that it never reads. The body is larger than the 1 MiB that a route
// gets, and binary, and it arrives byte for byte. A dynamic route that forwards
// receives the body first, so the same limits apply to it as to any route.
func TestStaticProxyStreamsTheBody(t *testing.T) {
	t.Parallel()
	up := httptest.NewServer(http.HandlerFunc(digestUpstream))
	t.Cleanup(up.Close)
	body := make([]byte, 1<<20+4096)
	for i := range body {
		body[i] = byte(i * 7) // every byte value, so not UTF-8
	}
	sum := sha256.Sum256(body)
	tap := NewTap(10)
	s := newProxyServer(t, up.URL, Options{MaxBody: 1 << 20, Tap: tap})

	r := httptest.NewRequest("POST", "/app/upload", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	want := fmt.Sprintf(`{"bytes":%d,"sha256":%q}`, len(body), hex.EncodeToString(sum[:]))
	if w.Code != http.StatusOK || testutil.CanonicalJSON(t, w.Body.Bytes()) != testutil.CanonicalJSON(t, []byte(want)) {
		t.Fatalf("static: %d %s, want the upstream to have the body whole: %s", w.Code, w.Body.String(), want)
	}
	entries, _, _ := tap.Since(0)
	req := entries[0].Request
	if !req.BodyRead || req.BodyBytes != len(body) || len(req.Body) != bodyLimit || !req.BodyTruncated || req.BodyPastLimit {
		t.Errorf("the tap kept read %v, %d of %d bytes, truncated %v, past the limit %v; want what passed, counted, and cut at %d",
			req.BodyRead, len(req.Body), req.BodyBytes, req.BodyTruncated, req.BodyPastLimit, bodyLimit)
	}

	r = httptest.NewRequest("POST", "/dynamic", bytes.NewReader(body))
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge || w.Header().Get(LiarHeader) != string(tagTooLarge) {
		t.Fatalf("dynamic: %d %s, want liar's 413", w.Code, w.Body.String())
	}
	r = httptest.NewRequest("POST", "/dynamic", bytes.NewReader(body[:100]))
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest || w.Header().Get(LiarHeader) != string(tagBadRequest) {
		t.Fatalf("dynamic, binary: %d %s, want liar's 400", w.Code, w.Body.String())
	}
}

// TestStaticProxyMarksABodyTheUpstreamLeft checks an upstream that answers
// without reading the body streamed to it. The tap counts what passed and
// marks that the body went on past that count.
func TestStaticProxyMarksABodyTheUpstreamLeft(t *testing.T) {
	t.Parallel()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(up.Close)
	tap := NewTap(10)
	s := newProxyServer(t, up.URL, Options{Tap: tap})
	body := strings.Repeat("x", 8<<20)
	r := httptest.NewRequest("POST", "/app/upload", strings.NewReader(body))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want the upstream's 401", w.Code)
	}
	entries, _, _ := tap.Since(0)
	if req := entries[0].Request; req.BodyBytes >= len(body) || !req.BodyPastLimit || !req.BodyTruncated {
		t.Errorf("%d bytes counted of %d, past the limit %v, truncated %v; want fewer, marked as going on", req.BodyBytes, len(body), req.BodyPastLimit, req.BodyTruncated)
	}
}

// TestStaticProxyThatFailsReadsTheBody checks that a static proxy route that
// does not evaluate is a config error. Nobody forwarded the body, so liar reads
// it for the tap, as for any body that liar answers itself.
func TestStaticProxyThatFailsReadsTheBody(t *testing.T) {
	t.Parallel()
	tap := NewTap(10)
	s := newProxyServer(t, "http://127.0.0.1:1", Options{Tap: tap})
	r := httptest.NewRequest("GET", "/bad/with-body", strings.NewReader("sent"))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError || w.Header().Get(LiarHeader) != string(tagConfigError) {
		t.Fatalf("%d %s, want a config error", w.Code, w.Body.String())
	}
	entries, _, _ := tap.Since(0)
	if req := entries[0].Request; !req.BodyRead || req.Body != "sent" {
		t.Errorf("body read %v %q, want it read", req.BodyRead, req.Body)
	}
}

// TestProxyGivesNoOtherOriginTheUpstream checks that a proxy route lets no page
// on another origin read the upstream. The upstream may allow any origin, as
// echoUpstream does with "*", but liar answers CORS for the route and drops
// the upstream's headers. So the origin decides as it does for any route:
// a loopback origin by default, every origin under CORSAny.
func TestProxyGivesNoOtherOriginTheUpstream(t *testing.T) {
	t.Parallel()
	up := httptest.NewServer(http.HandlerFunc(echoUpstream))
	defer up.Close()
	tests := []struct {
		name   string
		opts   Options
		origin string
		want   string
	}{
		{"another origin", Options{CORS: true}, "https://evil.example", ""},
		{"a loopback origin", Options{CORS: true}, "http://localhost:3000", "http://localhost:3000"},
		{"another origin under CORSAny", Options{CORS: true, CORSAny: true}, "https://evil.example", "https://evil.example"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newProxyServer(t, up.URL, tt.opts)
			r := httptest.NewRequest("GET", "/app/x", nil)
			r.Header.Set("Origin", tt.origin)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusTeapot {
				t.Fatalf("status = %d, want the upstream's 418: %s", w.Code, w.Body.String())
			}
			got := w.Header().Values("Access-Control-Allow-Origin")
			if (tt.want == "" && len(got) != 0) || (tt.want != "" && (len(got) != 1 || got[0] != tt.want)) {
				t.Fatalf("Access-Control-Allow-Origin = %q, want %q", got, tt.want)
			}
		})
	}
}
