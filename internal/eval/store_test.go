package eval

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeStore counts which collections an evaluation read.
type fakeStore struct {
	mu    sync.Mutex
	colls map[string]map[string]any
	err   error
	reads []string
}

func (f *fakeStore) Names() []string {
	var names []string
	for n := range f.colls {
		names = append(names, n)
	}
	return names
}

func (f *fakeStore) Collection(name string) (map[string]any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, name)
	c, ok := f.colls[name]
	return c, ok
}

func (f *fakeStore) Get(name, key string) (any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, name+"."+key)
	rec, ok := f.colls[name][key]
	return rec, ok
}

func (f *fakeStore) Rows(string) ([]any, bool)     { return nil, false }
func (f *fakeStore) NextID(string) (float64, bool) { return 0, false }
func (f *fakeStore) List(string, string, []any, int, int) (int, []any, bool) {
	return 0, nil, false
}

func (f *fakeStore) Err() error { return f.err }

func TestReqStoreIsLazyPerCollection(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "store-hand.jsonnet")
	fs := &fakeStore{colls: map[string]map[string]any{
		"stock":    {"widget": map[string]any{"qty": 1.0}},
		"orders":   {},
		"tickets":  {},
		"settings": {"current": map[string]any{"theme": "light"}},
		"counters": {"hits": map[string]any{"n": 0.0}},
		"docs":     {},
	}}
	// GET /settings reads one collection of six.
	got, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/settings", Method: "GET", Req: Request{}, Store: fs})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"body":{"theme":"light"}}`; !jsonEqual(t, got, want) {
		t.Fatalf("result = %s, want %s", got, want)
	}
	if len(fs.reads) != 1 || fs.reads[0] != "settings" {
		t.Fatalf("collections read = %v, want only settings", fs.reads)
	}
}

func TestRequestEchoHasNoStore(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "store-crud.jsonnet")
	fs := &fakeStore{colls: map[string]map[string]any{"users": {"1": map[string]any{"id": 1.0}}}}

	got, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/echo", Method: "POST", Req: Request{Method: "POST", Body: map[string]any{"a": 1.0}}, Store: fs})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "store") {
		t.Fatalf("the echoed request includes the store: %s", got)
	}
}

func TestStoreNativeWithoutASnapshot(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "store-hand.jsonnet")

	// With no store attached, req.store is empty. A route that never reads it
	// is not affected.
	if _, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/hits", Method: "GET", Req: Request{}}); err == nil {
		t.Fatal("a route that reads a collection that is not there succeeded")
	}
	// Calling the native itself gives the reason.
	_, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/direct", Method: "GET", Req: Request{}})
	if err == nil || !strings.Contains(err.Error(), "the written data exists only while serving") {
		t.Fatalf("err = %v, want the native to say there is no data", err)
	}
}

func TestStoreErrorIsReturnedVerbatim(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "store-crud.jsonnet")
	boom := &Error{Msg: "RUNTIME ERROR: couldn't open import \"data.json\""}
	fs := &fakeStore{err: boom}

	// A route that does not read the store is not affected by its error.
	if _, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/echo", Method: "POST", Req: Request{}, Store: fs}); err != nil {
		t.Fatalf("a route that never reads the store failed: %v", err)
	}
	_, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/_dump", Method: "GET", Req: Request{}, Store: fs})
	var got *Error
	if !errors.As(err, &got) || got != boom {
		t.Fatalf("err = %v (%T), want the store's own error, unwrapped", err, err)
	}
}

func TestInitialStore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		router  string
		want    string
		wantErr string
	}{
		{"declared", "store-crud.jsonnet", `{"tagged":{},"users":{"1":{"id":1,"name":"al","tier":"gold"},"10":{"id":10,"name":"cy","tier":"free"},"2":{"id":2,"name":"bob","tier":"free"}}}`, ""},
		{"not declared", "valid.jsonnet", `{}`, ""},
		{"fails to evaluate", "store-broken.jsonnet", "", "no-such-data.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := vmFor(t, tt.router)
			got, err := v.InitialStore(context.Background())
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !jsonEqual(t, got, tt.want) {
				t.Fatalf("InitialStore = %s, want %s", got, tt.want)
			}
		})
	}
}

// The hidden field is not a route. It is not in the table, and it does not
// make a router with an initial store look like it has a route called "store".
func TestRouteTableSkipsTheInitialStore(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "store-crud.jsonnet")
	entries, err := v.RouteTable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Pattern == "store" {
			t.Fatalf("route table lists the initial store: %+v", e)
		}
	}
}

// jsonEqual reports whether two JSON documents are equal, ignoring key order.
func jsonEqual(t *testing.T, got []byte, want string) bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatalf("invalid JSON %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("invalid JSON %s: %v", want, err)
	}
	ga, _ := json.Marshal(a)
	gb, _ := json.Marshal(b)
	return string(ga) == string(gb)
}

func TestChecks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		router  string
		want    []string
		wantErr string
	}{
		{"declared", "checks.jsonnet", []string{"users[1].id: 1 is also users[0]'s id"}, ""},
		{"not declared", "valid.jsonnet", []string{}, ""},
		{"not an array", "checks-not-array.jsonnet", nil, "must be an array of strings, got string"},
		{"an element is not a string", "checks-non-string.jsonnet", nil, "element 1 is object"},
		{"fails to evaluate", "checks-raises.jsonnet", nil, "no-such-check.libsonnet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := vmFor(t, tt.router)
			got, err := v.Checks(context.Background())
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("Checks = %q, want %q", got, tt.want)
			}
		})
	}
}

// The checks are hidden, so they are not a route. A route never evaluates
// them.
func TestRouteTableSkipsTheChecks(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "checks-raises.jsonnet")
	entries, err := v.RouteTable(context.Background())
	if err != nil {
		t.Fatalf("a router whose checks fail did not load: %v", err)
	}
	for _, e := range entries {
		if e.Pattern == "checks" {
			t.Fatalf("route table lists the checks: %+v", e)
		}
	}
}

// TestStoreNativesRefuseAMisuse checks that a store native names the mistake
// when it is called with a collection that is not a name, a key that is not a
// string, or a collection that the router never declared.
func TestStoreNativesRefuseAMisuse(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "store-misuse.jsonnet")
	notes := &fakeStore{colls: map[string]map[string]any{"notes": {}}}
	tests := []struct {
		pattern string
		wantErr string
	}{
		{"/name", "std.native('store'): collection must be a string, got float64"},
		{"/key", "std.native('store.get'): key must be a string, got float64"},
		{"/undeclared", "std.native('store.rows'): no collection \"nope\" (declared: [notes]); declare it in the liar file's hidden `store::` field"},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			_, err := v.EvaluateRoute(context.Background(), Call{Pattern: tt.pattern, Method: "GET", Store: notes})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// TestCallStateDoesNotLeak checks that the store, the store's error and the
// trace belong only to the call that carried them. A pooled VM serves one
// request after another. If any of them were left behind, the next call would
// read it or write to it.
func TestCallStateDoesNotLeak(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "call-state.jsonnet")
	ctx := context.Background()
	notes := &fakeStore{colls: map[string]map[string]any{"notes": {"a": map[string]any{"text": "first"}}}}
	broken := &fakeStore{err: &Error{Msg: "RUNTIME ERROR: the initial store"}}

	var first strings.Builder
	got, err := v.EvaluateRoute(ctx, Call{Pattern: "/notes", Method: "GET", Store: notes, Trace: &first})
	if err != nil || !jsonEqual(t, got, `{"body":["notes"]}`) {
		t.Fatalf("first call = %s, %v; want the store's collections", got, err)
	}
	firstTrace := first.String()
	if !strings.Contains(firstTrace, "read notes") {
		t.Fatalf("first call's trace = %q, want its std.trace", firstTrace)
	}

	tests := []struct {
		name    string
		call    Call
		want    string // the result, when wantErr is empty
		wantErr string
	}{
		{"req.store is empty without a store", Call{Pattern: "/notes", Method: "GET"}, `{"body":[]}`, ""},
		{"the native has no data without a store", Call{Pattern: "/direct", Method: "GET"}, "", "the written data exists only while serving"},
		{"a store's error is its call's", Call{Pattern: "/direct", Method: "GET", Store: broken}, "", "the initial store"},
		{"a later failure is the route's own, not the earlier store's", Call{Pattern: "/broken", Method: "GET", Store: notes}, "", "the route itself"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var trace strings.Builder
			tt.call.Trace = &trace
			got, err := v.EvaluateRoute(ctx, tt.call)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("err = %v", err)
			case tt.wantErr == "" && !jsonEqual(t, got, tt.want):
				t.Fatalf("result = %s, want %s", got, tt.want)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
			if first.String() != firstTrace {
				t.Fatalf("the first call's trace was written to again: %q", first.String())
			}
		})
	}

	// A store also does not outlive its call into an evaluation that is not a
	// route's.
	if _, err := v.Checks(ctx); err == nil || !strings.Contains(err.Error(), "the written data exists only while serving") {
		t.Fatalf("Checks after a call with a store: err = %v, want no data to read", err)
	}
}
