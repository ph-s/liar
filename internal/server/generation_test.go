package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// gatedBody is a request body whose first Read announces itself and then waits
// to be released. The request reads the body after it has resolved the table
// and pool it will run against, and before it takes its snapshot of the data.
// A reload that lands while a request is parked here is the case where the code
// the request holds and the data it will read come from different generations.
type gatedBody struct {
	reading chan struct{}
	release chan struct{}
	r       io.Reader
}

func newGatedBody(s string) *gatedBody {
	return &gatedBody{reading: make(chan struct{}), release: make(chan struct{}), r: strings.NewReader(s)}
}

func (g *gatedBody) Read(p []byte) (int, error) {
	select {
	case <-g.reading:
	default:
		close(g.reading)
		<-g.release
	}
	return g.r.Read(p)
}

// TestReloadDuringARequestKeepsCodeAndDataTogether checks the invariant that a
// reload must hold: a request runs one generation's router code against that
// generation's data. A request that resolved the old router and then met data
// seeded by a reload that removed a collection must not run the old code on
// that data. Doing so would give a 500 that names a collection the new router
// never declared.
func TestReloadDuringARequestKeepsCodeAndDataTogether(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `{
  store:: { items: { a: { n: 1 } } },
  '/x': { POST: function(req) { body: { gen: 1, items: std.length(std.objectFields(req.store.items)) } } },
}`)

	s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}

	body := newGatedBody(`{}`)
	r := httptest.NewRequest("POST", "/x", body)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.ServeHTTP(w, r)
	}()
	<-body.reading // the request holds generation 1

	testutil.WriteFile(t, router, `{
  store:: { people: { p: { name: 'x' } } },
  '/x': { GET: function(req) { body: { gen: 2 } }, POST: function(req) { body: { gen: 2, people: std.length(std.objectFields(req.store.people)) } } },
}`)
	testutil.Bump(t, router)
	if code, got := getBody(t, s); code != http.StatusOK || got != `{"gen":2}` {
		t.Fatalf("the request that triggers the reload: %d %s, want 200 {\"gen\":2}", code, got)
	}

	close(body.release)
	<-done
	if w.Code != http.StatusOK || testutil.CanonicalJSON(t, w.Body.Bytes()) != `{"gen":2,"people":1}` {
		t.Fatalf("the in-flight request: %d %s, want 200 {\"gen\":2,\"people\":1}, generation 2's code on generation 2's data", w.Code, w.Body.String())
	}
}

// TestRestartedRequestKeepsItsCountNumber checks that a request that starts
// over on the reloaded router takes one number from req.count, not two. The
// reload did not reset the counters, so a second take would leave a gap that
// no request ever saw.
func TestRestartedRequestKeepsItsCountNumber(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	src := func(gen int) string {
		return `{ '/x': { POST: function(req) { body: { gen: ` + strconv.Itoa(gen) + `, n: req.count.server } },
                  GET: function(req) { body: { gen: ` + strconv.Itoa(gen) + `, n: req.count.server } } } }`
	}
	testutil.WriteFile(t, router, src(1))

	s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}

	body := newGatedBody(`{}`)
	r := httptest.NewRequest("POST", "/x", body)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.ServeHTTP(w, r)
	}()
	<-body.reading

	testutil.WriteFile(t, router, src(2))
	testutil.Bump(t, router)
	if _, got := getBody(t, s); got != `{"gen":2,"n":1}` {
		t.Fatalf("the request that triggers the reload = %s, want {\"gen\":2,\"n\":1}", got)
	}

	close(body.release)
	<-done
	if got := testutil.CanonicalJSON(t, w.Body.Bytes()); got != `{"gen":2,"n":2}` {
		t.Fatalf("the in-flight request = %s, want {\"gen\":2,\"n\":2}: generation 2's code, the second number", got)
	}
	if _, got := getBody(t, s); got != `{"gen":2,"n":3}` {
		t.Fatalf("the next request = %s, want {\"gen\":2,\"n\":3}", got)
	}
}

// TestRequestsDoNotWaitForAReload checks that a reload does not hold up
// requests. While one request builds the next generation, another request that
// sees the same edit is answered at once from the current generation, with its
// error if it has one. The edit is served once the build is published.
func TestRequestsDoNotWaitForAReload(t *testing.T) {
	tests := []struct {
		name     string
		before   string
		wantCode int
		wantBody string
	}{
		{"a router that loaded", `{ '/x': { GET: { body: { gen: 1 } } } }`, http.StatusOK, `{"gen":1}`},
		{"a router that did not", `{ '/x': `, http.StatusInternalServerError, "ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := filepath.Join(t.TempDir(), "liar.jsonnet")
			testutil.WriteFile(t, router, tt.before)
			s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, Log: LogQuiet, ErrOut: &bytes.Buffer{}})

			// Hold the lock as the request that builds the next generation holds
			// it.
			s.reloading.Lock()
			testutil.WriteFile(t, router, `{ '/x': { GET: { body: { gen: 2 } } } }`)
			testutil.Bump(t, router)
			answered := make(chan struct{})
			var code int
			var got string
			go func() {
				defer close(answered)
				code, got = getBody(t, s)
			}()
			select {
			case <-answered:
			case <-time.After(5 * time.Second):
				s.reloading.Unlock()
				t.Fatal("a request waited for the reload another request was building")
			}
			s.reloading.Unlock()
			if code != tt.wantCode || !strings.Contains(got, tt.wantBody) {
				t.Fatalf("during the build: %d %s, want %d and %s from the current generation", code, got, tt.wantCode, tt.wantBody)
			}

			if code, got := getBody(t, s); code != http.StatusOK || got != `{"gen":2}` {
				t.Fatalf("after the build: %d %s, want 200 {\"gen\":2}", code, got)
			}
		})
	}
}
