package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/server"
	"github.com/ph-s/liar/internal/testutil"
)

// callbackListener stands in for the client that an imported mock calls back. It is a server
// that the test owns, and it keeps every request that it gets.
type callbackListener struct {
	*httptest.Server
	mu  sync.Mutex
	got []gotRequest
}

type gotRequest struct {
	method, target, body string
	header               http.Header
}

func newCallbackListener(t *testing.T) *callbackListener {
	t.Helper()
	l := &callbackListener{}
	l.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		l.mu.Lock()
		l.got = append(l.got, gotRequest{r.Method, r.URL.RequestURI(), string(body), r.Header.Clone()})
		l.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(l.Close)
	return l
}

// wait returns what the listener got. It returns when the listener has n requests, or when a
// while has passed and there are fewer. It waits a little longer after the n-th request, so
// that a request beyond the expected number is seen too.
func (l *callbackListener) wait(n int) []gotRequest {
	deadline := time.Now().Add(5 * time.Second)
	if n == 0 {
		deadline = time.Now()
	}
	for time.Now().Before(deadline) {
		l.mu.Lock()
		have := len(l.got)
		l.mu.Unlock()
		if have >= n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]gotRequest(nil), l.got...)
}

// TestImportedCallbacksSend serves the callbacks fixture as liar import writes it. For each
// request, it checks what a listener receives against what the callbacks of the spec describe.
// Each supported expression is read from the request or the response. Callbacks go out after a
// success only. A request that names no callback URL sends nothing, and its response is still
// served.
func TestImportedCallbacksSend(t *testing.T) {
	t.Parallel()
	const job = `{"id":"job-1","percent":50,"state":"running"}`
	type sent struct {
		method, target string
		header         map[string]string
		body           string // compared as JSON if it starts with {; "-" means no body
	}
	tests := []struct {
		name       string
		method     string
		target     string // {{l}} is the listener's URL
		header     map[string]string
		body       string
		wantStatus int
		want       []sent
	}{
		{name: "a stateful create sends what its request and its stored record name",
			method: "POST", target: "/subscriptions", body: `{"topic":"orders","callbackUrl":"{{l}}"}`, wantStatus: 201,
			want: []sent{
				{"POST", "/created", map[string]string{"Content-Type": "application/json"}, `{"kind":"subscription.created"}`},
				// data/ seeds the record with id 1, so the create makes id 2.
				{"PUT", "/subscriptions/2?id=2", nil, ""},
			}},
		{name: "a create without the callback field is answered and sends nothing",
			method: "POST", target: "/subscriptions", body: `{"topic":"orders"}`, wantStatus: 201},
		{name: "a refused body sends nothing",
			method: "POST", target: "/subscriptions", body: `{"callbackUrl":"{{l}}"}`, wantStatus: 422},
		{name: "a status Prefer picks sends nothing",
			method: "POST", target: "/subscriptions", header: map[string]string{"Prefer": "code=422"}, body: `{"topic":"orders","callbackUrl":"{{l}}"}`, wantStatus: 422},
		{name: "a run sends each callback whose URL the request names, by name, then method",
			method: "POST", target: "/jobs/7/run?notify={{l}}", header: map[string]string{"X-Audit": "{{l}}"}, wantStatus: 202,
			want: []sent{
				{"NOTIFY", "/audit/POST", map[string]string{"Content-Type": "text/plain"}, "job started"},
				{"POST", "/echo?of=http://example.com/jobs/7/run?notify={{l}}", nil, "-"},
				{"POST", "/jobs/7", map[string]string{"X-Signature": "t=1,v1=abc", "X-Attempt": "1"}, job},
				{"QUERY", "/jobs/7", nil, `{"since":0}`},
			}},
		{name: "a callback whose URL is missing is left out, and the rest go",
			method: "POST", target: "/jobs/7/run?notify={{l}}", wantStatus: 202,
			want: []sent{
				{"POST", "/echo?of=http://example.com/jobs/7/run?notify={{l}}", nil, "-"},
				{"POST", "/jobs/7", nil, job},
				{"QUERY", "/jobs/7", nil, `{"since":0}`},
			}},
		{name: "a URL that is not http or https is left out",
			method: "POST", target: "/jobs/7/run?notify=ftp://127.0.0.1/x", wantStatus: 202},
		{name: "a create whose callback URL has no host sends nothing and is still answered",
			method: "POST", target: "/subscriptions", body: `{"topic":"orders","callbackUrl":"http://"}`, wantStatus: 201},
		{name: "a query URL with no host and a header URL that is not http or https are both left out",
			method: "POST", target: "/jobs/7/run?notify=http%3A%2F%2F", header: map[string]string{"X-Audit": "ftp://x"}, wantStatus: 202},
		{name: "an escaped slash in a path id is a slash in the callback, and a space in the callback URL is %20",
			method: "POST", target: "/jobs/j%2F1/run?notify={{l}}/a+b", wantStatus: 202,
			want: []sent{
				{"POST", "/a%20b/echo?of=http://example.com/jobs/j%2F1/run?notify={{l}}/a+b", nil, "-"},
				{"POST", "/a%20b/jobs/j/1", nil, job},
				{"QUERY", "/a%20b/jobs/j/1", nil, `{"since":0}`},
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newCallbackListener(t)
			fill := func(s string) string { return strings.ReplaceAll(s, "{{l}}", l.URL) }
			log := &lineWriter{}
			// Each case has its own import and its own server. The ids that a create makes
			// and the log then belong to that case alone.
			caseDir := t.TempDir()
			if _, stderr, code := runIn(t, caseDir, "import", filepath.Join(specs, "callbacks", "openapi.yaml")); code != 0 {
				t.Fatalf("liar import: exit %d\n%s", code, stderr)
			}
			srv := server.New(server.Options{
				Eval:   eval.Options{RouterPath: filepath.Join(caseDir, "liar.jsonnet")},
				Log:    server.LogVerbose,
				ErrOut: log,
			})
			if err := srv.LoadError(); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(tt.method, fill(tt.target), strings.NewReader(fill(tt.body)))
			if tt.body != "" {
				r.Header.Set("Content-Type", "application/json")
			}
			for k, v := range tt.header {
				r.Header.Set(k, fill(v))
			}
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, r)
			if w.Code != tt.wantStatus || w.Header().Get("Liar") != "" {
				t.Fatalf("status = %d (Liar %q), want %d; body %s\nlog:\n%s", w.Code, w.Header().Get("Liar"), tt.wantStatus, w.Body, log)
			}
			got := l.wait(len(tt.want))
			if len(got) != len(tt.want) {
				t.Fatalf("listener got %d requests, want %d: %v\nlog:\n%s", len(got), len(tt.want), got, log)
			}
			for i, want := range tt.want {
				g := got[i]
				if g.method != want.method || g.target != fill(want.target) {
					t.Errorf("request %d = %s %s, want %s %s", i, g.method, g.target, want.method, fill(want.target))
				}
				for k, v := range want.header {
					if g.header.Get(k) != v {
						t.Errorf("request %d: %s = %q, want %q", i, k, g.header.Get(k), v)
					}
				}
				switch {
				case want.body == "-" && g.body != "":
					t.Errorf("request %d: body %q, want none", i, g.body)
				case strings.HasPrefix(want.body, "{") && !testutil.SameJSON(t, g.body, want.body):
					t.Errorf("request %d: body %s, want %s", i, g.body, want.body)
				case want.body != "" && want.body != "-" && !strings.HasPrefix(want.body, "{") && g.body != want.body:
					t.Errorf("request %d: body %q, want %q", i, g.body, want.body)
				}
			}
		})
	}
}

// TestImportedWebhookHelperSends fires the helper that liar import writes for the webhook of
// the spec. It fires the helper from a route, as the mark in the helper says to. It then checks
// what the listener receives against what the spec describes: the method, the example of the
// required header, and the example of the body.
func TestImportedWebhookHelperSends(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, stderr, code := runIn(t, dir, "import", filepath.Join(specs, "callbacks", "openapi.yaml")); code != 0 {
		t.Fatalf("liar import: exit %d\n%s", code, stderr)
	}
	testutil.WriteFile(t, filepath.Join(dir, "fire.jsonnet"), `
local webhooks = import 'lib/webhooks.libsonnet';
(import 'liar.jsonnet') + {
  '/fire': { POST(req): { status: 202, body: null, send: [webhooks.jobFinished(req.query.to + '/finished')] } },
}
`)
	l := newCallbackListener(t)
	srv := server.New(server.Options{Eval: eval.Options{RouterPath: filepath.Join(dir, "fire.jsonnet")}, ErrOut: &lineWriter{}})
	if err := srv.LoadError(); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequest("POST", "/fire?to="+l.URL, nil))
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", w.Code, w.Body)
	}
	got := l.wait(1)
	if len(got) != 1 {
		t.Fatalf("listener got %d requests, want 1: %v", len(got), got)
	}
	// The example goes through the constructor of Job, as the example of a response does. The
	// example leaves out percent, so the constructor draws a value for it.
	const finished = `{"id":"job-1","percent":762,"state":"done"}`
	g := got[0]
	if g.method != "POST" || g.target != "/finished" || g.header.Get("X-Signature") != "t=1,v1=abc" || !testutil.SameJSON(t, g.body, finished) {
		t.Errorf("got %s %s, X-Signature %q, body %s; want POST /finished, t=1,v1=abc and the example", g.method, g.target, g.header.Get("X-Signature"), g.body)
	}
}
