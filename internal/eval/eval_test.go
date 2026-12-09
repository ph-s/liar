package eval

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

var testdataDir = testutil.RootPath("testdata/routers") + "/"

func vmFor(t *testing.T, name string) *VM {
	t.Helper()
	v, err := New(Options{RouterPath: testdataDir + name})
	if err != nil {
		t.Fatalf("New(%s): %v", name, err)
	}
	return v
}

// errText renders an error with forward slashes, so that an assertion that
// names a fixture path also holds on Windows. eval.New resolves the router to
// an absolute path, and go-jsonnet reports back whatever separator it was
// given.
func errText(err error) string {
	return filepath.ToSlash(err.Error())
}

func TestRouteTable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		router  string
		want    []RouteEntry
		wantErr string // substring; empty means no error expected
	}{
		{
			name:   "valid: static, dynamic, and param routes all extracted",
			router: "valid.jsonnet",
			want: []RouteEntry{
				{Pattern: "/echo", Type: "object", Methods: []string{"POST"}},
				{Pattern: "/health", Type: "object", Methods: []string{"GET"}},
				{Pattern: "/users/{id}", Type: "object", Methods: []string{"GET"}},
			},
		},
		{
			// The point of this case: route values that would fail if forced or called
			// are still listed, because std.objectFields never forces them.
			name:   "lazy: route values that would fail if forced are still listed",
			router: "lazy.jsonnet",
			want: []RouteEntry{
				{Pattern: "/boom", Type: "object", Methods: []string{"GET", "POST"}},
			},
		},
		{
			name:   "bad-value: a non-object route value is reported, not rejected here",
			router: "bad-value.jsonnet",
			want: []RouteEntry{
				{Pattern: "/nope", Type: "string", Methods: []string{}},
			},
		},
		{
			name:   "bad-handler: extraction succeeds; the bad method value is Session-invisible until evaluated",
			router: "bad-handler.jsonnet",
			want: []RouteEntry{
				{Pattern: "/weird", Type: "object", Methods: []string{"GET"}},
			},
		},
		{
			name:   "duplicate-params: extraction succeeds, router.Load rejects it",
			router: "duplicate-params.jsonnet",
			want: []RouteEntry{
				{Pattern: "/a/{id}/b/{id}", Type: "object", Methods: []string{"GET"}},
			},
		},
		{
			// Unlike error/1÷0, "Unknown variable" is a static name-resolution error.
			// go-jsonnet raises it as soon as any part of the file is forced, not only
			// when the broken field is touched. std.objectFields(router) already forces
			// the whole file's AST, so extraction fails here. Laziness protects only
			// against genuine runtime errors in a handler's body.
			name:    "malformed: an unknown-variable reference fails extraction itself",
			router:  "malformed.jsonnet",
			wantErr: "testdata/routers/malformed.jsonnet:3:29-47 Unknown variable: undefined_variable",
		},
		{
			name:    "non-object: router does not evaluate to an object at all",
			router:  "non-object.jsonnet",
			wantErr: "must evaluate to an object, got array",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := vmFor(t, tt.router)
			got, err := v.RouteTable(context.Background())

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("RouteTable() succeeded, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(errText(err), tt.wantErr) {
					t.Fatalf("RouteTable() error = %q, want substring %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("RouteTable(): %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("RouteTable() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestEvaluateRoute(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "valid.jsonnet")

	tests := []struct {
		name    string
		pattern string
		method  string
		req     Request
		want    string // JSON
	}{
		{
			name:    "static route ignores the request",
			pattern: "/health",
			method:  "GET",
			req:     Request{Method: "GET"},
			want:    `{"body":{"ok":true}}`,
		},
		{
			name:    "dynamic route echoes the body and sets status",
			pattern: "/echo",
			method:  "POST",
			req:     Request{Method: "POST", Body: map[string]any{"hello": "world"}},
			want:    `{"status":201,"body":{"hello":"world"}}`,
		},
		{
			name:    "dynamic route reads an extracted path param",
			pattern: "/users/{id}",
			method:  "GET",
			req:     Request{Method: "GET", Path: map[string]string{"id": "7"}},
			want:    `{"body":{"id":"7"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := v.EvaluateRoute(context.Background(), Call{Pattern: tt.pattern, Method: tt.method, Req: tt.req})
			if err != nil {
				t.Fatalf("EvaluateRoute(): %v", err)
			}
			if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(tt.want)) {
				t.Fatalf("EvaluateRoute() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestEvaluateRouteMalformed(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "malformed.jsonnet")
	_, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/broken", Method: "GET", Req: Request{Method: "GET"}})
	if err == nil {
		t.Fatal("EvaluateRoute() succeeded, want error")
	}
	const want = "testdata/routers/malformed.jsonnet:3:29-47 Unknown variable: undefined_variable"
	if !strings.Contains(errText(err), want) {
		t.Fatalf("EvaluateRoute() error = %q, want substring %q", err.Error(), want)
	}
}

func TestEvaluateRouteBadHandlerType(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "bad-handler.jsonnet")
	_, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/weird", Method: "GET", Req: Request{Method: "GET"}})
	if err == nil {
		t.Fatal("EvaluateRoute() succeeded, want error")
	}
	const want = "value must be a function or object, got string"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("EvaluateRoute() error = %q, want substring %q", err.Error(), want)
	}
}

func TestEvaluateRouteNormalizesNilMaps(t *testing.T) {
	t.Parallel()
	// A route body that reads `'x' in req.query` must never see a null query
	// object because the caller left it as a nil Go map.
	v := vmFor(t, "valid.jsonnet")
	got, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/users/{id}", Method: "GET", Req: Request{Method: "GET", Path: map[string]string{"id": "1"}}})
	if err != nil {
		t.Fatalf("EvaluateRoute(): %v", err)
	}
	if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(`{"body":{"id":"1"}}`)) {
		t.Fatalf("EvaluateRoute() = %s", got)
	}
}
