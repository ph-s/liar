package router

import (
	"reflect"
	"testing"
)

func buildTable(t *testing.T, entries []Entry) *Table {
	t.Helper()
	table, err := Load(entries)
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	return table
}

// TestLookupPrecedence pins the main precedence rule: /users/me must beat
// /users/{id} for GET /users/me. It runs end to end over the real
// precedence.jsonnet fixture (eval.RouteTable, then Load, then Table.Lookup).
func TestLookupPrecedence(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "precedence.jsonnet")
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}

	tests := []struct {
		name       string
		path       string
		wantRaw    string
		wantParams map[string]string
		wantOK     bool
	}{
		{
			name:       "literal beats param for the exact literal path",
			path:       "/users/me",
			wantRaw:    "/users/me",
			wantParams: map[string]string{},
			wantOK:     true,
		},
		{
			name:       "param matches anything else under /users/",
			path:       "/users/42",
			wantRaw:    "/users/{id}",
			wantParams: map[string]string{"id": "42"},
			wantOK:     true,
		},
		{
			name:       "wildcard captures every remaining segment joined by /",
			path:       "/files/a/b/c",
			wantRaw:    "/files/{path...}",
			wantParams: map[string]string{"path": "a/b/c"},
			wantOK:     true,
		},
		{
			name:   "wildcard requires at least one segment by default",
			path:   "/files",
			wantOK: false,
		},
		{
			name:   "no pattern matches at all",
			path:   "/nonexistent",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			route, params, ok := table.Lookup(tt.path)
			if ok != tt.wantOK {
				t.Fatalf("Lookup(%q) ok = %v, want %v (route=%v)", tt.path, ok, tt.wantOK, route)
			}
			if !ok {
				return
			}
			if route.Pattern.Raw != tt.wantRaw {
				t.Fatalf("Lookup(%q) matched %q, want %q", tt.path, route.Pattern.Raw, tt.wantRaw)
			}
			if !reflect.DeepEqual(params, tt.wantParams) {
				t.Fatalf("Lookup(%q) params = %#v, want %#v", tt.path, params, tt.wantParams)
			}
		})
	}
}

// TestLookupIgnoresMethod tests that matching is path-first. The most specific
// matching pattern wins, whichever methods it declares. Lookup has no method
// parameter, so the caller checks Route.Methods and decides between 404 and
// 405.
func TestLookupIgnoresMethod(t *testing.T) {
	t.Parallel()
	table := buildTable(t, []Entry{
		{Pattern: "/users/{id}", Methods: []string{"GET"}},
		{Pattern: "/users/me", Methods: []string{"POST"}},
	})

	route, _, ok := table.Lookup("/users/me")
	if !ok {
		t.Fatal("Lookup(/users/me) did not match")
	}
	if route.Pattern.Raw != "/users/me" {
		t.Fatalf("Lookup(/users/me) matched %q, want /users/me even though it only declares POST", route.Pattern.Raw)
	}
	if len(route.Methods) != 1 || route.Methods[0] != "POST" {
		t.Fatalf("Route.Methods = %v, want [POST]", route.Methods)
	}
}

func TestLookupWildcardNeedsASegment(t *testing.T) {
	t.Parallel()
	table := buildTable(t, []Entry{
		{Pattern: "/files/{path...}", Methods: []string{"GET"}},
	})
	if _, _, ok := table.Lookup("/files"); ok {
		t.Fatal("Lookup(/files) matched, want no match: a wildcard needs at least one segment")
	}
	if _, params, ok := table.Lookup("/files/a"); !ok || params["path"] != "a" {
		t.Fatalf("Lookup(/files/a) = %v, %v, want path=a", params, ok)
	}
}

func TestLookupIgnoresATrailingSlash(t *testing.T) {
	t.Parallel()
	table := buildTable(t, []Entry{
		{Pattern: "/users", Methods: []string{"GET"}},
	})
	for _, path := range []string{"/users", "/users/"} {
		if _, _, ok := table.Lookup(path); !ok {
			t.Errorf("Lookup(%s) did not match /users", path)
		}
	}
	if _, _, ok := table.Lookup("/users//"); ok {
		t.Error("Lookup(/users//) matched, want only one trailing slash ignored")
	}
}

// TestLookupDecodesSegmentsAfterSplitting tests that Lookup takes the escaped
// path and decodes each segment only after the split. A %2F then belongs to one
// parameter and does not divide the path in two.
func TestLookupDecodesSegmentsAfterSplitting(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "precedence.jsonnet")
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}

	tests := []struct {
		name        string
		escapedPath string
		wantPattern string
		wantParams  map[string]string
	}{
		{
			name:        "an encoded slash stays within one parameter",
			escapedPath: "/users/a%2Fb",
			wantPattern: "/users/{id}",
			wantParams:  map[string]string{"id": "a/b"},
		},
		{
			name:        "a real slash still divides segments",
			escapedPath: "/files/a/b",
			wantPattern: "/files/{path...}",
			wantParams:  map[string]string{"path": "a/b"},
		},
		{
			name:        "other escapes decode too",
			escapedPath: "/users/hello%20world",
			wantPattern: "/users/{id}",
			wantParams:  map[string]string{"id": "hello world"},
		},
		{
			name:        "a decoded literal still matches its pattern",
			escapedPath: "/users/m%65",
			wantPattern: "/users/me",
			wantParams:  map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			route, params, ok := table.Lookup(tt.escapedPath)
			if !ok {
				t.Fatalf("Lookup(%q) did not match", tt.escapedPath)
			}
			if route.Pattern.Raw != tt.wantPattern {
				t.Fatalf("Lookup(%q) matched %q, want %q", tt.escapedPath, route.Pattern.Raw, tt.wantPattern)
			}
			if !reflect.DeepEqual(params, tt.wantParams) {
				t.Fatalf("Lookup(%q) params = %#v, want %#v", tt.escapedPath, params, tt.wantParams)
			}
		})
	}
}

// TestLookupRejectsAMalformedEscape tests that a malformed escape is not a
// match. It must not crash, and it must not give a 500 for the client's own
// URL.
func TestLookupRejectsAMalformedEscape(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "precedence.jsonnet")
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if _, _, ok := table.Lookup("/users/%zz"); ok {
		t.Fatal("Lookup() matched a path with a malformed escape sequence, want no match")
	}
}
