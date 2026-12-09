package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/store"
	"github.com/ph-s/liar/internal/testutil"
)

func evalOptions(router string) eval.Options { return eval.Options{RouterPath: router} }

// step is one request in a sequence that runs against one server, in order. A
// write is then followed by the requests that should see it.
type step struct {
	name    string
	method  string
	target  string
	body    string // sent as application/json when set
	headers map[string]string

	wantStatus int
	// wantBody is compared as JSON. "" means the body must be empty.
	wantBody string
	// wantHeader is checked if it is set.
	wantHeader map[string]string
	// wantContains is checked against the raw body instead. It suits an error
	// message when the JSON shape is not the point of the test.
	wantContains []string
}

func doStep(t *testing.T, s *Server, st step) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if st.body != "" {
		r = httptest.NewRequest(st.method, st.target, strings.NewReader(st.body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(st.method, st.target, nil)
	}
	for k, v := range st.headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func runSteps(t *testing.T, s *Server, steps []step) {
	t.Helper()
	for _, st := range steps {
		w := doStep(t, s, st)
		if w.Code != st.wantStatus {
			t.Fatalf("%s: %s %s = %d, want %d; body %s", st.name, st.method, st.target, w.Code, st.wantStatus, w.Body)
		}
		for k, v := range st.wantHeader {
			if got := w.Header().Get(k); got != v {
				t.Fatalf("%s: header %s = %q, want %q", st.name, k, got, v)
			}
		}
		for _, sub := range st.wantContains {
			if !strings.Contains(w.Body.String(), sub) {
				t.Fatalf("%s: body %s, want it to contain %q", st.name, w.Body, sub)
			}
		}
		if len(st.wantContains) > 0 {
			continue
		}
		if st.wantBody == "" {
			if w.Body.Len() != 0 {
				t.Fatalf("%s: body = %s, want empty", st.name, w.Body)
			}
			continue
		}
		if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), testutil.CanonicalJSON(t, []byte(st.wantBody)); got != want {
			t.Fatalf("%s: body = %s, want %s", st.name, got, want)
		}
	}
}

// TestStoreAPICombinators covers the api combinators: the CRUD verbs,
// read-after-write through the list, the one-row lookup and a filter, a
// transform of what a client sent, and a reset route written in the router
// file.
func TestStoreAPICombinators(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "store-crud.jsonnet", Options{})
	runSteps(t, s, []step{
		{name: "initial list, numeric key order", method: "GET", target: "/users", wantStatus: 200,
			wantBody: `{"total":3,"limit":20,"offset":0,"items":[{"id":1,"name":"al","tier":"gold"},{"id":2,"name":"bob","tier":"free"},{"id":10,"name":"cy","tier":"free"}]}`},
		{name: "create mints the next id", method: "POST", target: "/users", body: `{"name":"di","tier":"gold"}`, wantStatus: 201,
			wantBody: `{"id":11,"name":"di","tier":"gold"}`},
		{name: "rows by name, numeric order", method: "GET", target: "/_rows", wantStatus: 200,
			wantBody: `[{"id":1,"name":"al","tier":"gold"},{"id":2,"name":"bob","tier":"free"},{"id":10,"name":"cy","tier":"free"},{"id":11,"name":"di","tier":"gold"}]`},
		{name: "rows from the object is refused with the call that works", method: "GET", target: "/_rows-object", wantStatus: 500,
			wantContains: []string{`store.rows takes the name of a collection, such as store.rows('orders'), not object`}},
		{name: "get by name", method: "GET", target: "/_get/2", wantStatus: 200,
			wantBody: `{"rec":{"id":2,"name":"bob","tier":"free"}}`},
		{name: "get of a key that is not there is null", method: "GET", target: "/_get/nope", wantStatus: 200,
			wantBody: `{"rec":null}`},
		{name: "the one-row lookup sees it", method: "GET", target: "/users/11", wantStatus: 200,
			wantBody: `{"id":11,"name":"di","tier":"gold"}`},
		{name: "the list and a filter see it", method: "GET", target: "/users?tier=gold", wantStatus: 200,
			wantBody: `{"total":2,"limit":20,"offset":0,"items":[{"id":1,"name":"al","tier":"gold"},{"id":11,"name":"di","tier":"gold"}]}`},
		{name: "put replaces and keeps the key", method: "PUT", target: "/users/11", body: `{"id":99,"name":"DI"}`, wantStatus: 200,
			wantBody: `{"id":11,"name":"DI"}`},
		{name: "patch merges and null removes a field", method: "PATCH", target: "/users/11", body: `{"name":null,"age":3}`, wantStatus: 200,
			wantBody: `{"id":11,"age":3}`},
		{name: "delete", method: "DELETE", target: "/users/11", wantStatus: 204},
		{name: "gone after a delete", method: "GET", target: "/users/11", wantStatus: 404,
			wantBody: `{"type":"about:blank","title":"Not Found","status":404,"detail":"not found","id":"11"}`},
		{name: "create with an existing key", method: "POST", target: "/users", body: `{"id":1,"name":"dup"}`, wantStatus: 409,
			wantBody: `{"type":"about:blank","title":"Conflict","status":409,"detail":"already exists","id":"1"}`},
		{name: "create with a client-chosen key", method: "POST", target: "/users", body: `{"id":"u-7","name":"ed"}`, wantStatus: 201,
			wantBody: `{"id":"u-7","name":"ed"}`},
		{name: "rows by name, string order once a key is not an integer", method: "GET", target: "/_rows", wantStatus: 200,
			wantBody: `[{"id":1,"name":"al","tier":"gold"},{"id":10,"name":"cy","tier":"free"},{"id":2,"name":"bob","tier":"free"},{"id":"u-7","name":"ed"}]`},
		{name: "one by a parameter named petId", method: "GET", target: "/pets/2", wantStatus: 200,
			wantBody: `{"id":2,"name":"bob","tier":"free"}`},
		{name: "put by petId", method: "PUT", target: "/pets/2", body: `{"name":"BOB"}`, wantStatus: 200,
			wantBody: `{"id":2,"name":"BOB"}`},
		{name: "patch by petId", method: "PATCH", target: "/pets/2", body: `{"tier":"gold"}`, wantStatus: 200,
			wantBody: `{"id":2,"name":"BOB","tier":"gold"}`},
		{name: "delete by petId", method: "DELETE", target: "/pets/2", wantStatus: 204},
		{name: "gone by petId", method: "GET", target: "/pets/2", wantStatus: 404,
			wantBody: `{"type":"about:blank","title":"Not Found","status":404,"detail":"not found","id":"2"}`},
		{name: "a param the route lacks names the one it has", method: "GET", target: "/misnamed/1", wantStatus: 500,
			wantContains: []string{`api: the route has no path parameter "id"; pass param='petId'`}},
		{name: "a body that is not an object", method: "POST", target: "/users", body: `[1]`, wantStatus: 400,
			wantBody: `{"type":"about:blank","title":"Bad Request","status":400,"detail":"the request body must be a JSON object"}`},
		{name: "put on a record that is not there", method: "PUT", target: "/users/99", body: `{"name":"x"}`, wantStatus: 404,
			wantBody: `{"type":"about:blank","title":"Not Found","status":404,"detail":"not found","id":"99"}`},
		{name: "a transform reshapes what is stored", method: "POST", target: "/tagged", body: `{"name":"t"}`, wantStatus: 201,
			wantBody: `{"id":1,"name":"t","source":"mock"}`},
		{name: "a transform applies to a patch too", method: "PATCH", target: "/tagged/1", body: `{"name":"u"}`, wantStatus: 200,
			wantBody: `{"id":1,"name":"u","source":"mock"}`},
		{name: "the dump route shows the collections", method: "GET", target: "/_dump", wantStatus: 200,
			wantContains: []string{`"tagged"`, `"u-7"`}},
		{name: "reset", method: "POST", target: "/_reset", wantStatus: 204},
		{name: "after the reset", method: "GET", target: "/users", wantStatus: 200,
			wantBody: `{"total":3,"limit":20,"offset":0,"items":[{"id":1,"name":"al","tier":"gold"},{"id":2,"name":"bob","tier":"free"},{"id":10,"name":"cy","tier":"free"}]}`},
		{name: "the other collection is reset too", method: "GET", target: "/tagged", wantStatus: 200,
			wantBody: `{"total":0,"limit":20,"offset":0,"items":[]}`},
	})
}

// TestStoreIsNotPartOfTheEchoedRequest checks that a route that returns the
// whole request does not give the written data to its client. req.store is a
// hidden field.
func TestStoreIsNotPartOfTheEchoedRequest(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "store-crud.jsonnet", Options{})
	w := doStep(t, s, step{method: "POST", target: "/echo", body: `{"a":1}`})
	if w.Code != 200 {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "store") || strings.Contains(w.Body.String(), `"al"`) {
		t.Fatalf("the echoed request carries the store: %s", w.Body)
	}
}

// TestStoreHandWrittenRoutes covers the routes that the store combinators do
// not cover, written by hand in the router file: a create across two
// collections, an action endpoint, a batch, a singleton and a GET with a side
// effect.
func TestStoreHandWrittenRoutes(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "store-hand.jsonnet", Options{})
	runSteps(t, s, []step{
		{name: "create across two collections, with a header", method: "POST", target: "/orders", body: `{"item":"widget","qty":2}`,
			wantStatus: 201, wantHeader: map[string]string{"Location": "/orders/1"},
			wantBody: `{"item":"widget","qty":2,"id":1,"status":"pending"}`},
		{name: "the second collection moved in the same write", method: "POST", target: "/orders", body: `{"item":"widget"}`,
			wantStatus: 409, wantBody: `{"error":"out of stock"}`},
		{name: "validation failure writes nothing", method: "POST", target: "/orders", body: `{"item":"gizmo"}`,
			wantStatus: 422, wantBody: `{"error":"unknown item"}`},
		{name: "list sees the order", method: "GET", target: "/orders", wantStatus: 200,
			wantBody: `[{"item":"widget","qty":2,"id":1,"status":"pending"}]`},
		{name: "action endpoint", method: "POST", target: "/orders/1/cancel", wantStatus: 200,
			wantBody: `{"item":"widget","qty":2,"id":1,"status":"cancelled"}`},
		{name: "action on a missing record", method: "POST", target: "/orders/9/cancel", wantStatus: 404,
			wantBody: `{"error":"not found"}`},
		{name: "batch commits every key", method: "POST", target: "/batch/tickets", body: `[{"id":"a"},{"id":"b"}]`,
			wantStatus: 201, wantBody: `{"created":2}`},
		{name: "batch is visible", method: "GET", target: "/tickets", wantStatus: 200, wantBody: `{"count":2}`},
		{name: "singleton write", method: "PUT", target: "/settings", body: `{"theme":"dark"}`, wantStatus: 200,
			wantBody: `{"theme":"dark"}`},
		{name: "singleton read", method: "GET", target: "/settings", wantStatus: 200, wantBody: `{"theme":"dark"}`},
		{name: "a GET with a side effect, 1", method: "GET", target: "/hits", wantStatus: 503, wantBody: `{"n":1}`},
		{name: "a GET with a side effect, 2", method: "GET", target: "/hits", wantStatus: 503, wantBody: `{"n":2}`},
		{name: "a GET with a side effect, 3", method: "GET", target: "/hits", wantStatus: 200, wantBody: `{"n":3}`},
		{name: "conditional write", method: "PUT", target: "/docs/a", body: `{"text":"y"}`,
			headers: map[string]string{"If-Match": "1"}, wantStatus: 200, wantBody: `{"v":2,"text":"y"}`},
		{name: "the same precondition is now stale", method: "PUT", target: "/docs/a", body: `{"text":"z"}`,
			headers: map[string]string{"If-Match": "1"}, wantStatus: 412, wantBody: `{"error":"stale"}`},
		{name: "the new precondition holds", method: "PUT", target: "/docs/a", body: `{"text":"z"}`,
			headers: map[string]string{"If-Match": "2"}, wantStatus: 200, wantBody: `{"v":3,"text":"z"}`},

		{name: "a response that cannot render commits nothing", method: "POST", target: "/bad-render", wantStatus: 500,
			wantContains: []string{"body must be a string for Content-Type text/plain"}},
		{name: "so the counter is where it was", method: "GET", target: "/hits", wantStatus: 200, wantBody: `{"n":4}`},

		{name: "a collection the router did not declare", method: "POST", target: "/unknown-collection", wantStatus: 500,
			wantContains: []string{`collection "nope" is not in the initial store (declared: counters, docs, orders, settings, stock, tickets)`}},
		{name: "store is not an object", method: "POST", target: "/bad-shape", wantStatus: 500,
			wantContains: []string{"route POST /bad-shape: store must be an object mapping collection names to objects of writes, got array"}},
		{name: "a collection write is not an object", method: "POST", target: "/bad-collection-shape", wantStatus: 500,
			wantContains: []string{"store.counters must be an object mapping keys to records (null deletes the key), got array"}},
		{name: "store beside proxy", method: "POST", target: "/with-proxy", wantStatus: 500,
			wantContains: []string{"an envelope with proxy has no other field", "remove store"}},
	})
}

// TestStoreInitialErrorIsScopedAndVerbatim checks that a broken initial store
// fails only the routes that read it, with the error of the import. Fixing the
// file brings the store back without a restart.
func TestStoreInitialErrorIsScopedAndVerbatim(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	src, err := os.ReadFile(fixtureDir + "store-broken.jsonnet")
	if err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, router, string(src))

	s := New(Options{Eval: evalOptions(router), ErrOut: &bytes.Buffer{}, Reload: true})
	if err := s.LoadError(); err != nil {
		t.Fatalf("a broken initial store failed the load: %v", err)
	}
	runSteps(t, s, []step{
		{name: "a route that never reads the store", method: "GET", target: "/plain", wantStatus: 200, wantBody: `{"ok":true}`},
	})

	w := doStep(t, s, step{method: "GET", target: "/users"})
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500: %s", w.Code, w.Body)
	}
	body := w.Body.String()
	if !strings.Contains(body, "no-such-data.json") {
		t.Fatalf("the error does not name the missing file: %s", body)
	}
	if strings.Contains(body, "RUNTIME ERROR: RUNTIME ERROR") || strings.Contains(body, "<liar:eval>") {
		t.Fatalf("the error is wrapped, not verbatim: %s", body)
	}

	// A dataset that was missing is not in the watched set. So the fix is
	// noticed through the router file, as for any import that failed to load.
	testutil.WriteFile(t, filepath.Join(dir, "no-such-data.json"), `{"1": {"id": 1}}`)
	testutil.WriteFile(t, router, string(src)+"\n")
	testutil.Bump(t, router)
	runSteps(t, s, []step{
		{name: "fixed without a restart", method: "GET", target: "/users", wantStatus: 200, wantBody: `{"1":{"id":1}}`},
	})
}

func TestStoreVisibleFieldGetsAHint(t *testing.T) {
	t.Parallel()
	s := New(Options{Eval: evalOptions(fixtureDir + "store-visible.jsonnet"), ErrOut: &bytes.Buffer{}})
	err := s.LoadError()
	if err == nil || !strings.Contains(err.Error(), "the initial store is a hidden field, written `store::`") {
		t.Fatalf("LoadError = %v, want the hint about `store::`", err)
	}
}

// TestStoreAcrossReload checks that what clients wrote survives an edit to a
// route, and that an edit to the initial store resets it.
func TestStoreAcrossReload(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	write := func(extraRoute, users string) {
		testutil.WriteFile(t, router, `local api = import 'liar/api.libsonnet';
local users = api.stored('users');
{
  store:: { users: api.index(`+users+`, 'id') },
  '/users': api.list(users) + api.create(users),
  `+extraRoute+`
}`)
		testutil.Bump(t, router)
	}
	count := func(s *Server) string {
		w := doStep(t, s, step{method: "GET", target: "/users"})
		return testutil.CanonicalJSON(t, w.Body.Bytes())
	}

	write("", `[{ id: 1 }]`)
	errOut := &bytes.Buffer{}
	s := New(Options{Eval: evalOptions(router), ErrOut: errOut, Reload: true})
	if err := s.LoadError(); err != nil {
		t.Fatal(err)
	}
	runSteps(t, s, []step{{name: "write", method: "POST", target: "/users", body: `{"name":"w"}`, wantStatus: 201, wantBody: `{"id":2,"name":"w"}`}})
	const withWrite = `{"items":[{"id":1},{"id":2,"name":"w"}],"limit":20,"offset":0,"total":2}`
	if got := count(s); got != withWrite {
		t.Fatalf("before the edit: %s", got)
	}

	write(`'/new': { GET: { body: 1 } },`, `[{ id: 1 }]`)
	if got := count(s); got != withWrite {
		t.Fatalf("an edit that left the initial store alone lost the write: %s", got)
	}
	if strings.Contains(errOut.String(), "initial store") {
		t.Fatalf("logged a reset that did not happen: %s", errOut)
	}

	write(`'/new': { GET: { body: 1 } },`, `[{ id: 1 }, { id: 7 }]`)
	if got, want := count(s), `{"items":[{"id":1},{"id":7}],"limit":20,"offset":0,"total":2}`; got != want {
		t.Fatalf("an edit to the initial store did not reset: %s", got)
	}
	if !strings.Contains(errOut.String(), "the initial store in") {
		t.Fatalf("a reset was not logged: %q", errOut)
	}
}

// TestStoreConcurrentWritesLoseNothing sends many requests that each read the
// store and write one more record than they read. It does so for every pool
// size and both commit strategies. A lost update shows as a duplicated id or a
// counter that comes up short.
func TestStoreConcurrentWritesLoseNothing(t *testing.T) {
	t.Parallel()
	const n = 48
	tests := []struct {
		name  string
		vms   int
		tries int // -1 keeps the default
	}{
		{"one VM, optimistic", 1, -1},
		{"eight VMs, optimistic", 8, -1},
		{"eight VMs, always exclusive", 8, 0},
		{"eight VMs, a single optimistic try", 8, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestServer(t, "store-hand.jsonnet", Options{VMs: tt.vms})
			if tt.tries >= 0 {
				s.optimisticTries = tt.tries
			}

			var wg sync.WaitGroup
			ids := make([]string, n)
			for i := range n {
				wg.Go(func() {
					w := doStep(t, s, step{method: "POST", target: "/tickets"})
					if w.Code != 201 {
						t.Errorf("POST /tickets = %d: %s", w.Code, w.Body)
						return
					}
					ids[i] = testutil.CanonicalJSON(t, w.Body.Bytes())
				})
			}
			wg.Wait()

			seen := map[string]bool{}
			for _, id := range ids {
				if seen[id] {
					t.Fatalf("id %s was minted twice", id)
				}
				seen[id] = true
			}
			w := doStep(t, s, step{method: "GET", target: "/tickets"})
			if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"count":`+strconv.Itoa(n)+`}`; got != want {
				t.Fatalf("tickets = %s, want %s: a write was lost", got, want)
			}
		})
	}
}

// A GET that increments a counter, hit concurrently: each response is a
// distinct n, and the sequence has no gaps.
func TestStoreConcurrentCounter(t *testing.T) {
	t.Parallel()
	const n = 40
	s := newTestServer(t, "store-hand.jsonnet", Options{VMs: 8})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var got []string
	for range n {
		wg.Go(func() {
			w := doStep(t, s, step{method: "GET", target: "/hits"})
			mu.Lock()
			got = append(got, testutil.CanonicalJSON(t, w.Body.Bytes()))
			mu.Unlock()
		})
	}
	wg.Wait()
	sort.Strings(got)
	want := make([]string, n)
	for i := range want {
		want[i] = `{"n":` + strconv.Itoa(i+1) + `}`
	}
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("counter responses = %v, want each of 1..%d once", got, n)
	}
}

// TestTransact tests transact directly, because it makes a read-modify-write
// safe. It covers both strategies. A commit that loses is evaluated again
// against the commit that won. A request that keeps losing falls back to the
// commit lock, and then it cannot lose.
func TestTransact(t *testing.T) {
	t.Parallel()
	newServer := func(t *testing.T) *Server {
		t.Helper()
		return newTestServer(t, "store-hand.jsonnet", Options{VMs: 1})
	}
	writesOf := func(key string) store.Writes {
		return store.Writes{"tickets": {key: map[string]any{"k": key}}}
	}

	t.Run("a lost commit is evaluated again against the winner", func(t *testing.T) {
		s := newServer(t)
		attempts := 0
		var sawOther []bool
		env, _, err := s.transact("POST /x", func(snap *store.Snapshot) (*envelope, []byte, error) {
			attempts++
			tickets, _ := snap.Collection("tickets")
			_, other := tickets["other"]
			sawOther = append(sawOther, other)
			if attempts == 1 {
				// Another request commits between the read and the write of this
				// one.
				if err := s.store.Commit(snap, writesOf("other")); err != nil {
					t.Fatal(err)
				}
			}
			return &envelope{Writes: writesOf("mine")}, nil, nil
		})
		if err != nil || env == nil {
			t.Fatalf("transact = %v, %v", env, err)
		}
		if attempts != 2 || sawOther[0] || !sawOther[1] {
			t.Fatalf("attempts = %d, saw the other write = %v; want 2 attempts, the second seeing it", attempts, sawOther)
		}
		tickets, _ := s.store.Current().Collection("tickets")
		if _, ok := tickets["mine"]; !ok || len(tickets) != 2 {
			t.Fatalf("tickets = %v, want both writes", tickets)
		}
	})

	t.Run("a request that keeps losing takes the lock and wins", func(t *testing.T) {
		s := newServer(t)
		attempts, exclusive := 0, 0
		_, _, err := s.transact("POST /x", func(snap *store.Snapshot) (*envelope, []byte, error) {
			attempts++
			if attempts <= s.optimisticTries {
				if err := s.store.Commit(snap, writesOf("rival"+strconv.Itoa(attempts))); err != nil {
					t.Fatal(err)
				}
			} else {
				exclusive++
			}
			return &envelope{Writes: writesOf("mine")}, nil, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if attempts != s.optimisticTries+1 || exclusive != 1 {
			t.Fatalf("attempts = %d, exclusive = %d; want %d and 1", attempts, exclusive, s.optimisticTries+1)
		}
		tickets, _ := s.store.Current().Collection("tickets")
		if len(tickets) != s.optimisticTries+1 {
			t.Fatalf("tickets = %v", tickets)
		}
	})

	t.Run("an error commits nothing", func(t *testing.T) {
		s := newServer(t)
		boom := errors.New("boom")
		before := s.store.Current()
		_, _, err := s.transact("POST /x", func(*store.Snapshot) (*envelope, []byte, error) {
			return nil, nil, boom
		})
		if !errors.Is(err, boom) || s.store.Current() != before {
			t.Fatalf("err = %v, snapshot moved = %v", err, s.store.Current() != before)
		}
	})

	t.Run("the locked path returns a route's error as it came", func(t *testing.T) {
		s := newServer(t)
		s.optimisticTries = 0
		boom := errors.New("RUNTIME ERROR: the route's own message")
		_, _, err := s.transact("POST /x", func(*store.Snapshot) (*envelope, []byte, error) {
			return nil, nil, boom
		})
		if err != boom { //nolint:errorlint // errors.Is would also accept a wrapped error, and the test must rule that out
			t.Fatalf("err = %q, want the route's error itself, not a wrapped one", err)
		}
	})

	t.Run("a request with no writes runs once and publishes nothing", func(t *testing.T) {
		s := newServer(t)
		attempts := 0
		before := s.store.Current()
		_, _, err := s.transact("GET /x", func(*store.Snapshot) (*envelope, []byte, error) {
			attempts++
			return &envelope{}, nil, nil
		})
		if err != nil || attempts != 1 || s.store.Current() != before {
			t.Fatalf("err = %v, attempts = %d", err, attempts)
		}
	})
}

// TestTraceIsTheCommittedAttemptsOnly checks traces. A request that writes may
// be evaluated more than once before its commit lands, and each evaluation
// traces again. The trace that -v and the tap report is the trace of the
// attempt whose answer was sent, once. The trace of an earlier attempt is
// dropped with its answer, on the optimistic path and on the locked path.
func TestTraceIsTheCommittedAttemptsOnly(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		rivals int // how many attempts of the request lose to another commit
	}{
		{"one lost optimistic commit", 1},
		{"every optimistic commit lost, then the locked path", defaultOptimisticTries},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, "store-trace.jsonnet", Options{VMs: 1})
			g := s.current()
			capture := &Capture{}
			ctx := context.WithValue(context.Background(), captureKey{}, capture)
			call := &routeCall{pattern: "/tickets", method: "POST", name: "POST /tickets", req: eval.Request{Method: "POST", Route: "/tickets"}}

			attempts := 0
			env, _, err := s.transact(call.name, func(snap *store.Snapshot) (*envelope, []byte, error) {
				attempts++
				env, body, err := s.run(ctx, g.pool, snap, call)
				if attempts <= tt.rivals {
					rival := store.Writes{"tickets": {"rival" + strconv.Itoa(attempts): map[string]any{}}}
					if err := s.store.Commit(snap, rival); err != nil {
						t.Fatal(err)
					}
				}
				return env, body, err
			})
			if err != nil {
				t.Fatal(err)
			}
			if attempts != tt.rivals+1 {
				t.Fatalf("attempts = %d, want %d", attempts, tt.rivals+1)
			}
			want := fmt.Sprintf("this attempt read %d tickets", tt.rivals)
			if got := string(capture.Trace); strings.Count(got, "this attempt read") != 1 || !strings.Contains(got, want) {
				t.Fatalf("trace = %q, want the last attempt's alone, %q", got, want)
			}
			if got := env.Writes["tickets"]; got["mine"+strconv.Itoa(tt.rivals)] == nil {
				t.Fatalf("committed %v, want the last attempt's write", got)
			}
		})
	}
}
