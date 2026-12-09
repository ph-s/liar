package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// received is one request that a listener got.
type received struct {
	Method, Path string
	Header       http.Header
	Body         string
	At           time.Time
}

// listener is a server that a test owns. It stands in for the component that
// the `send` of a route calls back. It answers each request with status and
// "ok", and it keeps what it got.
type listener struct {
	*httptest.Server
	mu     sync.Mutex
	got    []received
	status int
}

func newListener(t *testing.T, status int) *listener {
	t.Helper()
	l := &listener{status: status}
	l.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		l.mu.Lock()
		l.got = append(l.got, received{r.Method, r.URL.RequestURI(), r.Header.Clone(), string(body), time.Now()})
		l.mu.Unlock()
		w.Header().Set("X-Listener", "yes")
		w.WriteHeader(l.status)
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(l.Close)
	return l
}

func (l *listener) requests() []received {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]received(nil), l.got...)
}

// sendJSON posts sends, a JSON list, to the fixture route path. It waits until
// the requests that the route sends are delivered.
func sendJSON(t *testing.T, s *Server, path, sends string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(sends))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	s.sending.Wait()
	return w
}

// What a route sends arrives as it was declared. That includes the method, the
// path and query, the headers, and the body rendered by the rules a response
// body follows. A request with no Content-Type gets the JSON type, as a response
// does. A request with no User-Agent gets the one that liar sets.
func TestSendDelivers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		entry      string // one entry of send, with {{url}} for the URL of the listener
		wantMethod string
		wantPath   string
		wantHeader map[string]string
		wantBody   string
	}{
		{"a JSON body, method POST by default",
			`{"url": "{{url}}/hooks/jobs?attempt=1", "body": {"id": "job-1", "state": "done"}}`,
			"POST", "/hooks/jobs?attempt=1",
			map[string]string{"Content-Type": "application/json", "User-Agent": "liar"},
			`{"id":"job-1","state":"done"}`},
		{"declared headers and method",
			`{"method": "PUT", "url": "{{url}}/h", "headers": {"X-Signature": "t=1,v1=abc", "User-Agent": "Stripe/1.0"}, "body": {"a": 1}}`,
			"PUT", "/h",
			map[string]string{"X-Signature": "t=1,v1=abc", "User-Agent": "Stripe/1.0"},
			`{"a":1}`},
		{"a text body is written as it is",
			`{"url": "{{url}}/h", "headers": {"Content-Type": "text/plain"}, "body": "line one\nline two"}`,
			"POST", "/h",
			map[string]string{"Content-Type": "text/plain"},
			"line one\nline two"},
		{"no body: no bytes and no Content-Type",
			`{"method": "GET", "url": "{{url}}/ping"}`,
			"GET", "/ping",
			map[string]string{"Content-Type": ""},
			""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newListener(t, http.StatusOK)
			s := newTestServer(t, "send.jsonnet", Options{})
			w := sendJSON(t, s, "/send", "["+strings.ReplaceAll(tt.entry, "{{url}}", l.URL)+"]")
			if w.Code != http.StatusAccepted {
				t.Fatalf("status = %d, want 202; body %s", w.Code, w.Body)
			}
			got := l.requests()
			if len(got) != 1 {
				t.Fatalf("listener got %d requests, want 1", len(got))
			}
			r := got[0]
			if r.Method != tt.wantMethod || r.Path != tt.wantPath {
				t.Errorf("got %s %s, want %s %s", r.Method, r.Path, tt.wantMethod, tt.wantPath)
			}
			for k, v := range tt.wantHeader {
				if r.Header.Get(k) != v {
					t.Errorf("header %s = %q, want %q", k, r.Header.Get(k), v)
				}
			}
			if r.Header.Get("Accept-Encoding") != "" {
				t.Errorf("Accept-Encoding = %q: a header the route did not declare went out", r.Header.Get("Accept-Encoding"))
			}
			if r.Body != tt.wantBody {
				t.Errorf("body = %q, want %q", r.Body, tt.wantBody)
			}
		})
	}
}

// Several requests go one after another, in order. Each waits for its delay,
// counted from the request before it. A callback that says "done" then never
// overtakes the callback that says "started".
func TestSendGoesInOrderAfterEachDelay(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusOK)
	s := newTestServer(t, "send.jsonnet", Options{})
	start := time.Now()
	sendJSON(t, s, "/send", fmt.Sprintf(`[
		{"url": "%[1]s/1", "delay": 40},
		{"url": "%[1]s/2"},
		{"url": "%[1]s/3", "delay": 40}
	]`, l.URL))
	got := l.requests()
	if len(got) != 3 {
		t.Fatalf("listener got %d requests, want 3", len(got))
	}
	for i, r := range got {
		if want := fmt.Sprintf("/%d", i+1); r.Path != want {
			t.Errorf("request %d went to %s, want %s", i, r.Path, want)
		}
	}
	if d := got[0].At.Sub(start); d < 40*time.Millisecond {
		t.Errorf("the first request came %s after the response, before its 40 ms delay", d)
	}
	if d := got[2].At.Sub(got[1].At); d < 40*time.Millisecond {
		t.Errorf("the third request came %s after the second, before its 40 ms delay", d)
	}
}

// A response that has a send is on the wire whole before anything is sent. Its
// length is declared, so flushing it cannot make it chunked.
func TestSendFollowsAWholeResponse(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusOK)
	s := newTestServer(t, "send.jsonnet", Options{})
	w := sendJSON(t, s, "/send", `[{"url": "`+l.URL+`/h"}]`)
	if got := w.Header().Get("Content-Length"); got != fmt.Sprint(w.Body.Len()) {
		t.Errorf("Content-Length = %q, want %d", got, w.Body.Len())
	}
	if !w.Flushed {
		t.Error("the response was not flushed before the send")
	}

	// A status with no body declares no length, and it still sends.
	w = sendJSON(t, s, "/send-204", `[{"url": "`+l.URL+`/h"}]`)
	if w.Code != http.StatusNoContent || w.Header().Get("Content-Length") != "" {
		t.Errorf("204: status %d, Content-Length %q; want 204 and none", w.Code, w.Header().Get("Content-Length"))
	}
	// A stream sends after it has ended.
	w = sendJSON(t, s, "/send-stream", `[{"url": "`+l.URL+`/h"}]`)
	if !strings.Contains(w.Body.String(), "data: two") {
		t.Errorf("stream body = %q, want both chunks", w.Body)
	}
	if n := len(l.requests()); n != 3 {
		t.Errorf("listener got %d requests, want 3: one after the 202, the 204 and the stream", n)
	}
}

// A send that is wrong in any way is a 500 for the route, before anything is
// written or sent. The mistake is in the router file. A test that sees a 500
// then sees it at once, and not in a log of what was sent.
func TestSendRefusesABadEntry(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, send, want string
	}{
		{"not a list", `{"url": "http://127.0.0.1:1"}`, "route POST /send: send must be an array of requests {method, url, headers, body, delay}, got object"},
		{"an entry that is not an object", `["http://127.0.0.1:1"]`, "route POST /send: send[0] must be an object {method, url, headers, body, delay}, got string"},
		{"an unknown field", `[{"url": "http://127.0.0.1:1", "after": 10}]`, "route POST /send: send[0]: unknown field(s) after; a request to send has only method, url, headers, body and delay"},
		{"no url", `[{"body": {}}]`, "route POST /send: send[0]: url is required"},
		{"a relative url", `[{"url": "/hooks"}]`, `route POST /send: send[0]: url must be an absolute http or https URL such as http://localhost:3000/webhooks, got "/hooks"`},
		{"another scheme", `[{"url": "ftp://127.0.0.1/x"}]`, "url must be an absolute http or https URL"},
		{"a url that is not a string", `[{"url": 1}]`, "send[0]: url must be a string, got number"},
		{"a method that is not one", `[{"method": "GE T", "url": "http://127.0.0.1:1"}]`, `send[0]: method "GE T" is not a valid HTTP method`},
		{"a header that frames the request", `[{"url": "http://127.0.0.1:1", "headers": {"Content-Length": "3"}}]`, `route POST /send: send[0]: header "Content-Length" is set by the server`},
		{"a negative delay", `[{"url": "http://127.0.0.1:1"}, {"url": "http://127.0.0.1:1", "delay": -1}]`, "route POST /send: send[1].delay -1 ms is out of range"},
		{"a body its Content-Type cannot write", `[{"url": "http://127.0.0.1:1", "headers": {"Content-Type": "text/plain"}, "body": {"a": 1}}]`, "route POST /send: send[0]: body must be a string for Content-Type text/plain, got object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, "send.jsonnet", Options{})
			w := sendJSON(t, s, "/send", tt.send)
			if w.Code != http.StatusInternalServerError || w.Header().Get(LiarHeader) != string(tagConfigError) {
				t.Fatalf("status %d, marker %q; want 500 config-error", w.Code, w.Header().Get(LiarHeader))
			}
			if !strings.Contains(w.Body.String(), tt.want) {
				t.Errorf("body = %q, want it to contain %q", w.Body, tt.want)
			}
		})
	}
}

// A proxy route has no send. It answers with what the upstream answers.
func TestSendIsNotAProxys(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "send.jsonnet", Options{})
	w := do(t, s, http.MethodPost, "/send-proxy", "")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "remove send") {
		t.Errorf("status %d, body %q; want 500 naming send", w.Code, w.Body)
	}
}

// liar reports what a listener answers and does nothing else with it. A 500 is
// not retried, and the next request in the list still goes.
func TestSendDoesNotRetry(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusInternalServerError)
	var out bytes.Buffer
	s := newTestServer(t, "send.jsonnet", Options{ErrOut: &out})
	sendJSON(t, s, "/send", fmt.Sprintf(`[{"url": "%[1]s/a"}, {"url": "%[1]s/b"}]`, l.URL))
	if got := l.requests(); len(got) != 2 || got[0].Path != "/a" || got[1].Path != "/b" {
		t.Fatalf("listener got %v, want /a once and /b once", got)
	}
	if want := "sent POST " + l.URL + "/a 500 "; !strings.Contains(out.String(), want) {
		t.Errorf("log = %q, want a line %q", out.String(), want)
	}
}

// A delivery that fails is logged with the reason, and the next delivery still
// goes.
func TestSendFailureIsLogged(t *testing.T) {
	t.Parallel()
	gone := httptest.NewServer(http.NotFoundHandler())
	goneURL := gone.URL
	gone.Close()
	l := newListener(t, http.StatusOK)
	var out bytes.Buffer
	s := newTestServer(t, "send.jsonnet", Options{ErrOut: &out})
	sendJSON(t, s, "/send", fmt.Sprintf(`[{"url": "%s/a"}, {"url": "%s/b"}]`, goneURL, l.URL))
	if want := "sent POST " + goneURL + "/a - (failed: "; !strings.Contains(out.String(), want) {
		t.Errorf("log = %q, want a line starting %q", out.String(), want)
	}
	if strings.Contains(out.String(), `Post "`) {
		t.Errorf("log = %q: the reason repeats the method and URL the line already shows", out.String())
	}
	if n := len(l.requests()); n != 1 {
		t.Errorf("listener got %d requests, want the second one", n)
	}
}

// Beyond loopback, a host is reached only if the policy names it. A refused host
// is never dialled and never looked up. liar refuses a name before DNS hears
// it.
func TestSendPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		policy SendPolicy
		addr   string
		names  bool
	}{
		{"loopback is not named, and need not be", SendPolicy{}, "127.0.0.1:80", false},
		{"any names every host", SendPolicy{Any: true}, "example.com:443", true},
		{"a host names every port on it", SendPolicy{Hosts: []string{"app"}}, "app:3000", true},
		{"a host:port names that port", SendPolicy{Hosts: []string{"app:3000"}}, "app:3000", true},
		{"and no other", SendPolicy{Hosts: []string{"app:3000"}}, "app:3001", false},
		{"names are compared without case", SendPolicy{Hosts: []string{"App.Internal"}}, "app.internal:80", true},
		{"an IPv6 entry in brackets", SendPolicy{Hosts: []string{"[fd00::1]:8080"}}, "[fd00::1]:8080", true},
		{"an IPv6 entry without", SendPolicy{Hosts: []string{"fd00::1"}}, "[fd00::1]:9", true},
		{"another host", SendPolicy{Hosts: []string{"app"}}, "db:5432", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.policy.names(tt.addr); got != tt.names {
				t.Errorf("names(%q) = %v, want %v", tt.addr, got, tt.names)
			}
		})
	}

	allows := []struct {
		url     string
		refused string
	}{
		{"http://127.0.0.1:9/h", ""},
		{"http://[::1]/h", ""},
		{"http://localhost:9/h", ""},
		{"https://app.localhost/h", ""},
		{"http://app:3000/h", ""},
		{"http://192.0.2.1/h", "192.0.2.1:80"},
		{"https://example.invalid/h", "example.invalid:443"},
		{"http://[2001:db8::1]/h", "[2001:db8::1]:80"},
		// An address written in another form is a name, and it is not loopback.
		{"http://2130706433/h", "2130706433:80"},
	}
	for _, tt := range allows {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatal(err)
		}
		err = SendPolicy{Hosts: []string{"app"}}.allows(u)
		r, refused := errors.AsType[*sendRefused](err)
		switch {
		case tt.refused == "" && err != nil:
			t.Errorf("allows(%q) = %v, want it allowed", tt.url, err)
		case tt.refused != "" && (!refused || r.addr != tt.refused):
			t.Errorf("allows(%q) = %v, want it refused as %s", tt.url, err, tt.refused)
		}
	}
}

// localhost and a loopback address are reached with no flag.
func TestSendReachesLoopbackByName(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusOK)
	s := newTestServer(t, "send.jsonnet", Options{})
	sendJSON(t, s, "/send", `[{"url": "`+strings.Replace(l.URL, "127.0.0.1", "localhost", 1)+`/h"}]`)
	if n := len(l.requests()); n != 1 {
		t.Errorf("listener got %d requests via localhost, want 1", n)
	}
}

// A refused delivery is a warning, and -q keeps it. The warning names the flag
// that would allow the delivery. The tap also keeps it, with the reason and no
// answer.
func TestSendRefusedIsAWarning(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	tap := NewTap(10)
	s := newTestServer(t, "send.jsonnet", Options{ErrOut: &out, Log: LogQuiet, Tap: tap})
	w := sendJSON(t, s, "/send", `[{"url": "http://192.0.2.1/hooks"}]`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want the route's 202: a refused send is not the response's failure", w.Code)
	}
	want := "liar: POST /send did not send POST http://192.0.2.1/hooks: 192.0.2.1:80 is not loopback, and only loopback is allowed; " +
		"name it with --send-to 192.0.2.1:80, or allow every host with --send-to-any\n"
	if out.String() != want {
		t.Errorf("stderr = %q, want %q", out.String(), want)
	}
	entries, _, _ := tap.Since(0)
	if len(entries) != 2 || entries[1].Sent == nil {
		t.Fatalf("tap = %+v, want the request and the refused send", entries)
	}
	if e := entries[1]; e.Status != 0 || !strings.Contains(e.Sent.Error, "--send-to 192.0.2.1:80") {
		t.Errorf("sent entry: status %d, error %q; want 0 and the reason", e.Status, e.Sent.Error)
	}
}

// The tap keeps a sent request as an entry of its own. The entry comes after the
// request whose response the sent request followed, and it points back to that
// request. It holds what liar sent and what the listener answered.
func TestSendInTheTap(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusOK)
	tap := NewTap(10)
	s := newTestServer(t, "send.jsonnet", Options{Tap: tap, Log: LogQuiet})
	sendJSON(t, s, "/send", `[{"url": "`+l.URL+`/hooks?x=1", "headers": {"X-Signature": "abc"}, "body": {"id": 1}}]`)

	entries, _, _ := tap.Since(0)
	if len(entries) != 2 {
		t.Fatalf("tap holds %d entries, want 2", len(entries))
	}
	req, sent := entries[0], entries[1]
	if req.Sent != nil {
		t.Errorf("the received request is marked sent: %+v", req.Sent)
	}
	if sent.Sent == nil || sent.Sent.Route != "POST /send" || sent.Sent.After != req.Seq || sent.Sent.Error != "" {
		t.Fatalf("sent = %+v, want route POST /send after seq %d", sent.Sent, req.Seq)
	}
	if sent.Method != http.MethodPost || sent.Path != l.URL+"/hooks?x=1" || sent.Matched != nil {
		t.Errorf("sent %s %s matched %v, want POST %s/hooks?x=1 and no route", sent.Method, sent.Path, sent.Matched, l.URL)
	}
	h := sent.Request.Headers
	if h.Get("X-Signature") != "abc" || h.Get("Host") != strings.TrimPrefix(l.URL, "http://") || h.Get("Content-Length") != "8" {
		t.Errorf("request headers = %v, want what went out, Host and Content-Length included", h)
	}
	if sent.Request.Body != `{"id":1}` || !sent.Request.BodyRead || sent.Request.BodyBytes != 8 {
		t.Errorf("request body = %q (%d bytes), want {\"id\":1}", sent.Request.Body, sent.Request.BodyBytes)
	}
	if sent.Status != http.StatusOK || sent.Body != "ok" || sent.Headers.Get("X-Listener") != "yes" {
		t.Errorf("answer = %d %q %v, want the listener's 200 ok", sent.Status, sent.Body, sent.Headers)
	}
	// In the JSON, the marker is there for a reader to filter on.
	b, _ := json.Marshal(sent)
	if !strings.Contains(string(b), `"sent":{"route":"POST /send","after":1}`) {
		t.Errorf("JSON = %s, want the sent field", b)
	}
}

// -v shows a sent request as curl -v shows a request that it sends. The block
// comes after the block of the request whose response the sent request
// followed. The default log shows a line for it.
func TestSendVerbose(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusOK)
	var out bytes.Buffer
	s := newTestServer(t, "send.jsonnet", Options{Log: LogVerbose, ErrOut: &out})
	sendJSON(t, s, "/send", `[{"url": "`+l.URL+`/hooks?x=1", "headers": {"X-Signature": "abc"}, "body": {"id": 1}}]`)
	got := out.String()
	host := strings.TrimPrefix(l.URL, "http://")
	request := strings.Index(got, "* POST /send 202")
	block := strings.Index(got, "* sent POST "+l.URL+"/hooks?x=1 200 ")
	if request < 0 || block < request {
		t.Fatalf("-v output, want the request's block then the sent one:\n%s", got)
	}
	for _, want := range []string{
		", after POST /send\n",
		"> POST /hooks?x=1 HTTP/1.1\n",
		"> Content-Type: application/json\n",
		"> Host: " + host + "\n",
		"> User-Agent: liar\n",
		"> X-Signature: abc\n",
		">\n{\"id\":1}\n",
		"< HTTP/1.1 200 OK\n",
		"< X-Listener: yes\n",
		"<\nok\n",
	} {
		if !strings.Contains(got[block:], want) {
			t.Errorf("sent block missing %q:\n%s", want, got[block:])
		}
	}

	out.Reset()
	s = newTestServer(t, "send.jsonnet", Options{ErrOut: &out})
	sendJSON(t, s, "/send", `[{"url": "`+l.URL+`/h"}]`)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "POST /send 202 ") || !strings.HasPrefix(lines[1], "sent POST "+l.URL+"/h 200 ") {
		t.Errorf("log = %q, want the request's line, then the sent one", out.String())
	}
}

// Nothing is sent for a response that was never written. Here the client went
// away during the delay of the route.
func TestSendNotAfterAClientThatWentAway(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusOK)
	s := newTestServer(t, "send.jsonnet", Options{})
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/send-delay", strings.NewReader(`[{"url": "`+l.URL+`/h"}]`))
	r.Header.Set("Content-Type", "application/json")
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	s.ServeHTTP(httptest.NewRecorder(), r)
	s.sending.Wait()
	if n := len(l.requests()); n != 0 {
		t.Errorf("listener got %d requests, want none", n)
	}
}

// EndWaits drops what is still waiting to be sent, because the server is
// shutting down.
func TestSendEndsWithTheServer(t *testing.T) {
	t.Parallel()
	l := newListener(t, http.StatusOK)
	s := newTestServer(t, "send.jsonnet", Options{})
	r := httptest.NewRequest(http.MethodPost, "/send", strings.NewReader(`[{"url": "`+l.URL+`/h", "delay": 60000}]`))
	r.Header.Set("Content-Type", "application/json")
	s.ServeHTTP(httptest.NewRecorder(), r)
	start := time.Now()
	s.EndWaits()
	s.sending.Wait()
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the send still waited %s after EndWaits", d)
	}
	if n := len(l.requests()); n != 0 {
		t.Errorf("listener got %d requests, want none", n)
	}
}

// TestSendDialsOnlyLoopbackForALocalhostName checks the dialer's own guard. A
// send to a localhost name passes the policy before any lookup, so a resolver
// that answered with another address could take it off the machine; the
// dialer refuses that address. No resolver on a test machine answers so for
// localhost, so the test runs the check the dialer installs on the addresses
// it would be given.
func TestSendDialsOnlyLoopbackForALocalhostName(t *testing.T) {
	t.Parallel()
	check := loopbackOnly("app.localhost:3000")
	tests := []struct {
		address string
		refused bool
	}{
		{"127.0.0.1:3000", false},
		{"127.5.6.7:3000", false},
		{"[::1]:3000", false},
		{"192.0.2.1:3000", true},
		{"[2001:db8::1]:3000", true},
		{"[::ffff:192.0.2.1]:3000", true},
		{"0.0.0.0:3000", true},
	}
	for _, tt := range tests {
		err := check("tcp", tt.address, nil)
		if (err != nil) != tt.refused {
			t.Errorf("%s: err = %v, want refused %v", tt.address, err, tt.refused)
		}
		if err != nil && !strings.Contains(err.Error(), "app.localhost:3000 resolved to "+tt.address+", which is not loopback") {
			t.Errorf("%s: error %q does not say what resolved to what", tt.address, err)
		}
	}
}

// TestSendDoesNotFollowARedirect checks that a 3xx is the listener's answer and
// nothing more. A webhook sender does not follow one, and following it would
// send the request, body and headers included, to a host the policy never
// looked at.
func TestSendDoesNotFollowARedirect(t *testing.T) {
	t.Parallel()
	target := newListener(t, http.StatusOK)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/stolen", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	tap := NewTap(10)
	s := newTestServer(t, "send.jsonnet", Options{Tap: tap})
	sendJSON(t, s, "/send", `[{"url": "`+redirect.URL+`/hooks", "body": {"secret": 1}}]`)

	if got := target.requests(); len(got) != 0 {
		t.Fatalf("the redirect's target got %d requests, want none: %+v", len(got), got)
	}
	entries, _, _ := tap.Since(0)
	if len(entries) != 2 || entries[1].Sent == nil || entries[1].Status != http.StatusTemporaryRedirect {
		t.Fatalf("tap = %+v, want the request and the send answered 307", entries)
	}
}
