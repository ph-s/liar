package server

import (
	"bytes"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// forwardProxy is an HTTP proxy like the one a company puts between a developer
// and everything beyond their machine, as HTTP_PROXY names it. It forwards a
// request in absolute form and tunnels an https request through CONNECT. For
// any host it is asked for, it dials target. So a test can name a host that no
// resolver knows and still reach a server that the test owns. The proxy keeps
// the host of each request it got.
type forwardProxy struct {
	*httptest.Server
	target string

	mu    sync.Mutex
	asked []string
}

func newForwardProxy(t *testing.T, target string) *forwardProxy {
	t.Helper()
	p := &forwardProxy{target: target}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.asked = append(p.asked, r.Method+" "+r.Host)
		p.mu.Unlock()
		if r.Method == http.MethodConnect {
			p.tunnel(w)
			return
		}
		out := r.Clone(r.Context())
		out.RequestURI = ""
		out.URL.Scheme, out.URL.Host = "http", p.target
		resp, err := (&http.Transport{}).RoundTrip(out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		maps.Copy(w.Header(), resp.Header)
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(p.Close)
	return p
}

// tunnel answers a CONNECT and joins the client to target until either side
// closes.
func (p *forwardProxy) tunnel(w http.ResponseWriter) {
	up, err := net.Dial("tcp", p.target)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer up.Close()
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, brw); done <- struct{}{} }()
	go func() { _, _ = io.Copy(conn, up); done <- struct{}{} }()
	<-done
}

func (p *forwardProxy) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.asked...)
}

// via returns the proxy in the form that -v, the tap and a 502 use.
func (p *forwardProxy) via() string { return strings.TrimPrefix(p.URL, "http://") }

func proxyFunc(t *testing.T, raw string) func(*http.Request) (*url.URL, error) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return http.ProxyURL(u)
}

// TestOutboundGoesThroughTheProxy checks that a proxy route and a send each
// reach a host beyond the machine through the proxy. They use http in absolute
// form and https through CONNECT.
func TestOutboundGoesThroughTheProxy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		scheme string
		target func(t *testing.T) *httptest.Server
		asked  string
	}{
		{"http", "http", func(t *testing.T) *httptest.Server {
			t.Helper()
			s := httptest.NewServer(http.HandlerFunc(echoUpstream))
			t.Cleanup(s.Close)
			return s
		}, "GET upstream.test"},
		{"https", "https", func(t *testing.T) *httptest.Server {
			t.Helper()
			s := httptest.NewTLSServer(http.HandlerFunc(echoUpstream))
			t.Cleanup(s.Close)
			return s
		}, "CONNECT upstream.test:443"},
	}
	for _, tt := range tests {
		t.Run(tt.name+", a proxy route", func(t *testing.T) {
			t.Parallel()
			fp := newForwardProxy(t, tt.target(t).Listener.Addr().String())
			s := newProxyServer(t, tt.scheme+"://upstream.test", Options{Proxy: proxyFunc(t, fp.URL)})
			w := do(t, s, "GET", "/app/x", "")
			if w.Code != http.StatusTeapot || !strings.Contains(w.Body.String(), `"host":"upstream.test"`) {
				t.Errorf("answer = %d %s, want the upstream's 418 for upstream.test", w.Code, w.Body.String())
			}
			if got := fp.requests(); len(got) != 1 || got[0] != tt.asked {
				t.Errorf("proxy was asked %q, want [%s]", got, tt.asked)
			}
		})
		t.Run(tt.name+", a send", func(t *testing.T) {
			t.Parallel()
			fp := newForwardProxy(t, tt.target(t).Listener.Addr().String())
			tap := NewTap(10)
			var out bytes.Buffer
			s := newTestServer(t, "send.jsonnet", Options{
				Tap: tap, Log: LogVerbose, ErrOut: &out,
				Proxy: proxyFunc(t, fp.URL),
				Send:  SendPolicy{Hosts: []string{"upstream.test"}},
			})
			sendJSON(t, s, "/send", `[{"method": "GET", "url": "`+tt.scheme+`://upstream.test/hooks"}]`)
			entries, _, _ := tap.Since(0)
			if len(entries) != 2 || entries[1].Sent == nil {
				t.Fatalf("tap = %+v, want the request and what it sent", entries)
			}
			sent := entries[1]
			if sent.Status != http.StatusTeapot || sent.Sent.Error != "" || sent.Sent.Via != fp.via() {
				t.Errorf("sent = %d %+v, want the upstream's 418 via %s", sent.Status, sent.Sent, fp.via())
			}
			if got := fp.requests(); len(got) != 1 || got[0] != tt.asked {
				t.Errorf("proxy was asked %q, want [%s]", got, tt.asked)
			}
			if !strings.Contains(out.String(), "* via proxy "+fp.via()+"\n") {
				t.Errorf("-v output, want the proxy named:\n%s", out.String())
			}
		})
	}
}

// TestOutboundLoopbackGoesDirect checks that loopback is never proxied. A proxy
// on the machine of a developer, or one that a company runs, cannot reach the
// listener of the mock. A send that liar allows as loopback stays on the
// machine.
func TestOutboundLoopbackGoesDirect(t *testing.T) {
	t.Parallel()
	fp := newForwardProxy(t, "127.0.0.1:1")
	l := newListener(t, http.StatusOK)
	s := newTestServer(t, "send.jsonnet", Options{Proxy: proxyFunc(t, fp.URL)})
	byName := strings.Replace(l.URL, "127.0.0.1", "localhost", 1)
	sendJSON(t, s, "/send", `[{"url": "`+l.URL+`/a"}, {"url": "`+byName+`/b"}]`)
	if n := len(l.requests()); n != 2 {
		t.Errorf("listener got %d requests, want 2", n)
	}
	if got := fp.requests(); len(got) != 0 {
		t.Errorf("proxy was asked %q, want nothing", got)
	}

	for _, raw := range []string{"http://127.0.0.1/", "http://[::1]:8080/", "http://localhost/", "https://app.localhost/", "http://APP.LOCALHOST./"} {
		u, _ := url.Parse(raw)
		if p, err := s.outboundProxy(&http.Request{URL: u}); p != nil || err != nil {
			t.Errorf("outboundProxy(%s) = %v, %v, want none", raw, p, err)
		}
		// The fetch for liar import shares this rule, whatever the environment
		// names.
		if p, err := EnvironmentProxy(&http.Request{URL: u}); p != nil || err != nil {
			t.Errorf("EnvironmentProxy(%s) = %v, %v, want none", raw, p, err)
		}
	}
	u, _ := url.Parse("http://example.test/")
	if p, _ := s.outboundProxy(&http.Request{URL: u}); p == nil || p.Host != fp.via() {
		t.Errorf("outboundProxy(%s) = %v, want %s", u, p, fp.via())
	}
}

// TestSendRefusedNeverReachesTheProxy checks that a host that --send-to does
// not allow is refused before the request goes to the transport. So the proxy
// never hears of it, and the refusal reads the same as it does without a
// proxy.
func TestSendRefusedNeverReachesTheProxy(t *testing.T) {
	t.Parallel()
	fp := newForwardProxy(t, "127.0.0.1:1")
	tap := NewTap(10)
	s := newTestServer(t, "send.jsonnet", Options{Tap: tap, Log: LogQuiet, Proxy: proxyFunc(t, fp.URL)})
	sendJSON(t, s, "/send", `[{"url": "http://hooks.test:3000/h"}]`)
	if got := fp.requests(); len(got) != 0 {
		t.Errorf("proxy was asked %q, want nothing", got)
	}
	entries, _, _ := tap.Since(0)
	if len(entries) != 2 || entries[1].Sent == nil {
		t.Fatalf("tap = %+v, want the request and the refused send", entries)
	}
	if e := entries[1].Sent; !strings.HasPrefix(e.Error, "hooks.test:3000 is not loopback") || e.Via != "" {
		t.Errorf("sent = %+v, want refused as not loopback, with no proxy", e)
	}
}

// TestOutboundProxyDownIsNamed checks that an unreachable proxy is named where
// the failure is reported. Then nobody reads the failure as a fault of the
// upstream or of the listener.
func TestOutboundProxyDownIsNamed(t *testing.T) {
	t.Parallel()
	down := downURL(t)
	via := strings.TrimPrefix(down, "http://")

	s := newProxyServer(t, "http://upstream.test", Options{Proxy: proxyFunc(t, down)})
	w := do(t, s, "GET", "/app/x", "")
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "route GET /app/{rest...}: proxy to http://upstream.test through proxy "+via+" failed: ") {
		t.Errorf("answer = %d %s, want a 502 naming the proxy", w.Code, w.Body.String())
	}

	tap := NewTap(10)
	s = newTestServer(t, "send.jsonnet", Options{
		Tap: tap, Log: LogQuiet, Proxy: proxyFunc(t, down),
		Send: SendPolicy{Any: true},
	})
	sendJSON(t, s, "/send", `[{"url": "http://hooks.test/h"}]`)
	entries, _, _ := tap.Since(0)
	if len(entries) != 2 || entries[1].Sent == nil {
		t.Fatalf("tap = %+v, want the request and the failed send", entries)
	}
	if e := entries[1].Sent; e.Error == "" || e.Via != via {
		t.Errorf("sent = %+v, want an error and via %s", e, via)
	}
}

// TestOutboundProxyDefaultsToTheEnvironment checks that with no Options.Proxy,
// the proxy comes from the environment: HTTP_PROXY, and NO_PROXY for the hosts
// that it leaves out. Go reads the variables once per process, so the test runs
// itself again with them set.
func TestOutboundProxyDefaultsToTheEnvironment(t *testing.T) {
	if os.Getenv("SERVER_TEST_PROXY_CHILD") == "1" {
		l := newListener(t, http.StatusOK)
		tap := NewTap(10)
		s := newTestServer(t, "send.jsonnet", Options{Tap: tap, Log: LogQuiet, Send: SendPolicy{Any: true}})
		sendJSON(t, s, "/send", `[{"url": "http://hooks.test/h"}]`)
		entries, _, _ := tap.Since(0)
		if len(entries) != 2 || entries[1].Status != http.StatusOK || entries[1].Sent.Via != os.Getenv("WANT_VIA") {
			t.Fatalf("tap = %+v, want hooks.test answered through %s", entries, os.Getenv("WANT_VIA"))
		}
		if n := len(l.requests()); n != 0 {
			t.Errorf("listener got %d requests directly, want them through the proxy", n)
		}
		u, _ := url.Parse("http://skipped.test/")
		if p, err := s.outboundProxy(&http.Request{URL: u}); p != nil || err != nil {
			t.Errorf("outboundProxy(%s) = %v, %v, want none: NO_PROXY names it", u, p, err)
		}
		return
	}
	t.Parallel()
	l := newListener(t, http.StatusOK)
	fp := newForwardProxy(t, l.Listener.Addr().String())
	//nolint:gosec // the test binary running itself, with arguments fixed here
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOutboundProxyDefaultsToTheEnvironment$", "-test.count=1")
	cmd.Env = append(os.Environ(),
		"SERVER_TEST_PROXY_CHILD=1",
		"WANT_VIA="+fp.via(),
		"HTTP_PROXY="+fp.URL,
		"HTTPS_PROXY=",
		"NO_PROXY=skipped.test",
	)
	// The lower-case names are blanked so the runner's own cannot steer the child, except on
	// Windows: there a name's case does not matter, so os/exec keeps the last of HTTP_PROXY and
	// http_proxy, and the blank would clear the proxy this test sets.
	if runtime.GOOS != "windows" {
		cmd.Env = append(cmd.Env, "http_proxy=", "https_proxy=", "no_proxy=")
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the test with HTTP_PROXY set failed: %v\n%s", err, out)
	}
	if got := fp.requests(); len(got) != 1 || got[0] != "POST hooks.test" {
		t.Errorf("proxy was asked %q, want [POST hooks.test]", got)
	}
}
