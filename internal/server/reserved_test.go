package server

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// TestStoreEndpoint checks GET /_liar/store and DELETE /_liar/store. GET
// returns the data as it stands, in a fixed order. DELETE puts the data back
// to the initial store and answers with what it now is. Both are marked as
// liar's. A key that a create minted is not minted again after the record is
// deleted, and a reset starts that count over. The endpoint answers only the
// methods that read or reset it.
func TestStoreEndpoint(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "store-crud.jsonnet", Options{})
	initial := `{"tagged":{},"users":{"1":{"id":1,"name":"al","tier":"gold"},"2":{"id":2,"name":"bob","tier":"free"},"10":{"id":10,"name":"cy","tier":"free"}}}`
	marked := map[string]string{LiarHeader: "store", "Content-Type": "application/json"}

	exact := func(name, method, target, want string) {
		t.Helper()
		w := do(t, s, method, target, "")
		if w.Code != http.StatusOK || w.Header().Get(LiarHeader) != "store" || w.Body.String() != want {
			t.Fatalf("%s: %s %s = %d %q, body %s\nwant 200, store, %s", name, method, target, w.Code, w.Header().Get(LiarHeader), w.Body, want)
		}
	}
	exact("the initial data, collections by name and keys in numeric order", "GET", "/_liar/store", initial)

	runSteps(t, s, []step{
		{name: "a create mints 11", method: "POST", target: "/users", body: `{"name":"di"}`, wantStatus: 201, wantBody: `{"id":11,"name":"di"}`},
		{name: "delete the top", method: "DELETE", target: "/users/11", wantStatus: 204},
		{name: "the next create mints 12, not 11 again", method: "POST", target: "/users", body: `{"name":"ed"}`, wantStatus: 201, wantBody: `{"id":12,"name":"ed"}`},
		{name: "the dump shows it, one trailing slash ignored", method: "GET", target: "/_liar/store/", wantStatus: 200, wantHeader: marked,
			wantContains: []string{`"12":{"id":12,"name":"ed"}`}},
		{name: "a reset answers the initial data", method: "DELETE", target: "/_liar/store", wantStatus: 200, wantHeader: marked,
			wantBody: initial},
		{name: "the routes see the reset", method: "GET", target: "/users/12", wantStatus: 404, wantBody: `{"detail":"not found","id":"12","status":404,"title":"Not Found","type":"about:blank"}`},
		{name: "and the id count starts over", method: "POST", target: "/users", body: `{"name":"fy"}`, wantStatus: 201, wantBody: `{"id":11,"name":"fy"}`},
		{name: "any other method is a 405 naming the ones it answers", method: "PUT", target: "/_liar/store", body: `{}`, wantStatus: 405,
			wantHeader: map[string]string{LiarHeader: "method-not-allowed", "Allow": "DELETE, GET, HEAD"},
			wantBody:   `{"detail":"route /_liar/store does not allow PUT (allowed: DELETE, GET, HEAD)","status":405,"title":"Method Not Allowed","type":"about:blank"}`},
		// net/http drops the body of a HEAD response on the wire, here as for a
		// route.
		{name: "HEAD answers like GET", method: "HEAD", target: "/_liar/store", wantStatus: 200, wantHeader: marked, wantContains: []string{`"users"`}},
		{name: "another path under the prefix is liar's 404", method: "GET", target: "/_liar/reset", wantStatus: 404,
			wantHeader: map[string]string{LiarHeader: "not-found"},
			wantBody:   `{"detail":"no route matches GET /_liar/reset","nearest":["/_liar/store"],"status":404,"title":"Not Found","type":"about:blank"}`},
	})
}

// TestStoreEndpointCountAndRouting checks that a request under the prefix never
// reaches a route, however general the route is. Such a request is not
// counted, because req.count numbers what routes answer. A reset puts req.count
// back with the data, as a reload that changes the initial store does. The
// prefix is matched decoded.
func TestStoreEndpointCountAndRouting(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "reserved-catchall.jsonnet", Options{})
	runSteps(t, s, []step{
		{name: "the wildcard answers a path of its own", method: "GET", target: "/anything", wantStatus: 200, wantBody: `{"routed":"anything"}`},
		{name: "but not one under the prefix", method: "GET", target: "/_liar/anything", wantStatus: 404, wantHeader: map[string]string{LiarHeader: "not-found"},
			wantContains: []string{"no route matches GET /_liar/anything"}},
		{name: "nor the prefix itself", method: "GET", target: "/_liar", wantStatus: 404, wantHeader: map[string]string{LiarHeader: "not-found"},
			wantContains: []string{"no route matches GET /_liar"}},
		{name: "an encoded underscore is the same path", method: "GET", target: "/%5Fliar/store", wantStatus: 200, wantHeader: map[string]string{LiarHeader: "store"},
			wantBody: `{"notes":{"1":{"id":1,"text":"first"}}}`},
		{name: "the count is of routed requests", method: "GET", target: "/count", wantStatus: 200, wantBody: `{"server":2,"route":1,"method":1}`},
		{name: "a reset", method: "DELETE", target: "/_liar/store", wantStatus: 200, wantBody: `{"notes":{"1":{"id":1,"text":"first"}}}`},
		{name: "starts the count over", method: "GET", target: "/count", wantStatus: 200, wantBody: `{"server":1,"route":1,"method":1}`},
	})
}

// TestStoreEndpointWhileTheRouterDoesNotLoad checks that the endpoint answers
// while the router does not load. The data belongs to the server. It is empty,
// because no initial store was ever read. A router that declares a pattern
// under the prefix does not load, and the error says why.
func TestStoreEndpointWhileTheRouterDoesNotLoad(t *testing.T) {
	t.Parallel()
	s := New(Options{Eval: eval.Options{RouterPath: fixtureDir + "reserved-declared.jsonnet"}, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err == nil || !strings.Contains(err.Error(), `route pattern "/_liar/reset": the path prefix /_liar/ is reserved`) {
		t.Fatalf("LoadError = %v, want the reserved prefix named", err)
	}
	runSteps(t, s, []step{
		{name: "a route answers the load error", method: "GET", target: "/ok", wantStatus: 500, wantHeader: map[string]string{LiarHeader: "config-error"},
			wantContains: []string{"reserved for liar's own endpoints"}},
		{name: "the data is still answered", method: "GET", target: "/_liar/store", wantStatus: 200, wantHeader: map[string]string{LiarHeader: "store"}, wantBody: `{}`},
	})
}

// TestStoreEndpointInitialStoreError checks the case where the initial store
// does not evaluate. A route that reads the data answers with that error, and
// so does the endpoint. The data the endpoint would show is the last data that
// did evaluate, and no route can see that.
func TestStoreEndpointInitialStoreError(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "store-broken.jsonnet", Options{})
	for _, method := range []string{"GET", "DELETE"} {
		w := do(t, s, method, "/_liar/store", "")
		if w.Code != http.StatusInternalServerError || w.Header().Get(LiarHeader) != "config-error" || !strings.Contains(w.Body.String(), "no-such-data.json") {
			t.Fatalf("%s /_liar/store = %d %q %s, want the initial store's error as a config error", method, w.Code, w.Header().Get(LiarHeader), w.Body)
		}
	}
}

// TestStoreEndpointAnswersNoCORS checks that no page on another origin can read
// or reset the data, whatever the origin and whatever the flags. The data is
// for the developer's own tools, curl and the MCP store tool, which send no
// Origin. A preflight is not answered, so a browser never sends the DELETE,
// and a GET carries no Access-Control-Allow-Origin, so the browser hides it.
func TestStoreEndpointAnswersNoCORS(t *testing.T) {
	t.Parallel()
	for _, opts := range []Options{{CORS: true}, {CORS: true, CORSAny: true}} {
		s := newTestServer(t, "store-crud.jsonnet", opts)
		for _, origin := range []string{"https://evil.example", "http://localhost:3000"} {
			t.Run(fmt.Sprintf("CORSAny=%v %s", opts.CORSAny, origin), func(t *testing.T) {
				for _, target := range []string{"/_liar/store", "/_liar/nothing"} {
					r := httptest.NewRequest("OPTIONS", target, nil)
					r.Header.Set("Origin", origin)
					r.Header.Set("Access-Control-Request-Method", "DELETE")
					w := httptest.NewRecorder()
					s.ServeHTTP(w, r)
					if w.Code == http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Access-Control-Allow-Methods") != "" {
						t.Fatalf("preflight of %s = %d, Allow-Origin %q, Allow-Methods %q, want it unanswered", target, w.Code, w.Header().Get("Access-Control-Allow-Origin"), w.Header().Get("Access-Control-Allow-Methods"))
					}

					r = httptest.NewRequest("GET", target, nil)
					r.Header.Set("Origin", origin)
					w = httptest.NewRecorder()
					s.ServeHTTP(w, r)
					for name := range w.Header() {
						if strings.HasPrefix(name, "Access-Control-") {
							t.Fatalf("GET %s carries %s: %q, want no CORS header", target, name, w.Header().Get(name))
						}
					}
				}
			})
		}
	}
}

// TestStoreEndpointIsInTheTap checks that a read or a reset of the data is
// traffic like any other. The tap records it, marked, with the endpoint as the
// match. An agent that reads the log then sees a reset among the requests
// around it.
func TestStoreEndpointIsInTheTap(t *testing.T) {
	t.Parallel()
	tap := NewTap(TapSize)
	s := newTestServer(t, "store-crud.jsonnet", Options{Tap: tap})
	do(t, s, "DELETE", "/_liar/store", "")
	entries, _, _ := tap.Since(0)
	if len(entries) != 1 {
		t.Fatalf("tap holds %d entries, want 1", len(entries))
	}
	e := entries[0]
	if e.Method != "DELETE" || e.Path != "/_liar/store" || e.Status != 200 || e.Marker != "store" || e.Matched == nil || e.Matched.Pattern != StorePath {
		t.Fatalf("entry = %+v", e)
	}
}

// TestStoreEndpointSeesAnEdit checks the case where the first request after an
// edit to store:: is one to /_liar/store. It sees the edit, as a route would.
// The read shows the new initial store, and a reset returns to it.
func TestStoreEndpointSeesAnEdit(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	write := func(notes string) {
		testutil.WriteFile(t, router, "{ store:: { notes: "+notes+" }, '/x': { GET: { body: 1 } } }")
		testutil.Bump(t, router)
	}
	write(`{ '1': { id: 1 } }`)
	s := New(Options{Eval: evalOptions(router), ErrOut: &bytes.Buffer{}, Reload: true})
	if err := s.LoadError(); err != nil {
		t.Fatal(err)
	}
	runSteps(t, s, []step{{name: "before", method: "GET", target: "/_liar/store", wantStatus: 200, wantBody: `{"notes":{"1":{"id":1}}}`}})
	write(`{ '1': { id: 1 }, '7': { id: 7 } }`)
	runSteps(t, s, []step{{name: "read after the edit", method: "GET", target: "/_liar/store", wantStatus: 200, wantBody: `{"notes":{"1":{"id":1},"7":{"id":7}}}`}})
	write(`{ '2': { id: 2 } }`)
	runSteps(t, s, []step{{name: "reset after the edit", method: "DELETE", target: "/_liar/store", wantStatus: 200, wantBody: `{"notes":{"2":{"id":2}}}`}})
}
