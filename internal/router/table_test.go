package router

import (
	"context"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

var testdataDir = testutil.RootPath("testdata/routers") + "/"

// loadFixture loads the route table of a router file the way the server does,
// with eval.VM.RouteTable and then Load. The tests then use the entries that a
// real router evaluates to, and not a hand-built list. The checks that the
// loader makes on each route's value before Load belong to the tests of
// internal/loader, because a test in this package cannot import it.
func loadFixture(t *testing.T, name string) (*Table, error) {
	t.Helper()
	v, err := eval.New(eval.Options{RouterPath: testdataDir + name})
	if err != nil {
		t.Fatalf("eval.New(%s): %v", name, err)
	}
	evaluated, err := v.RouteTable(context.Background())
	if err != nil {
		t.Fatalf("RouteTable(%s): %v", name, err)
	}
	entries := make([]Entry, len(evaluated))
	for i, e := range evaluated {
		entries[i] = Entry{Pattern: e.Pattern, Methods: e.Methods}
	}
	return Load(entries)
}

func TestLoadValid(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "valid.jsonnet")
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	// Each route in valid.jsonnet has one method, so one row is one route.
	rows := table.Rows()
	if len(rows) != 3 {
		t.Fatalf("Rows() has %d entries, want 3: %+v", len(rows), rows)
	}
}

func TestLoadRejections(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		router  string
		wantErr string
	}{
		{
			name:    "duplicate-params: same param name twice in one pattern",
			router:  "duplicate-params.jsonnet",
			wantErr: `duplicate parameter "id"`,
		},
		{
			// The test pins the remedy, and not only the word "ambiguous".
			// Renaming a path parameter can never resolve the tie, because
			// specificity is computed on the normalized form, which erases
			// parameter names. So the message must not advise it.
			name:    "ambiguous: two single-param patterns tie in specificity",
			router:  "ambiguous.jsonnet",
			wantErr: "parameter names are not part of matching, so remove one or make a segment literal",
		},
		{
			name:    "wildcard-not-last: wildcard is not the final segment",
			router:  "wildcard-not-last.jsonnet",
			wantErr: "must be the final segment",
		},
		{
			name:    "bad-pattern: pattern has no leading slash",
			router:  "bad-pattern.jsonnet",
			wantErr: `must start with "/"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := loadFixture(t, tt.router)
			if err == nil {
				t.Fatalf("Load(%s) succeeded, want error containing %q", tt.router, tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load(%s) error = %q, want substring %q", tt.router, err.Error(), tt.wantErr)
			}
		})
	}
}

func TestLoadSortsBySpecificity(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "precedence.jsonnet")
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	// Each route in precedence.jsonnet has one method, so one row is one route.
	rows := table.Rows()
	got := make([]string, len(rows))
	for i, r := range rows {
		got[i] = r.Pattern
	}
	// A literal beats a param, and a param beats a wildcard. All three
	// patterns have distinct normalized forms, so this order is unambiguous.
	want := []string{"/users/me", "/users/{id}", "/files/{path...}"}
	if len(got) != len(want) {
		t.Fatalf("Rows() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Rows()[%d] = %q, want %q (full order: %v)", i, got[i], want[i], got)
		}
	}
}

// TestLoadReservedPrefix tests that the reserved prefix belongs to liar. A
// router that declares anything under it, or its own path, does not load, and
// the message names the prefix. A segment that only starts with the same
// letters, or the same name further down the path, belongs to the router.
func TestLoadReservedPrefix(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern  string
		reserved bool
	}{
		{"/_liar/store", true},
		{"/_liar/anything/else", true},
		{"/_liar/{x}", true},
		{"/_liar/{rest...}", true},
		{"/_liar", true},
		{"/_liarish", false},
		{"/api/_liar/store", false},
		{"/{x}/store", false},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			_, err := Load([]Entry{{Pattern: tt.pattern, Methods: []string{"GET"}}})
			switch {
			case tt.reserved && (err == nil || !strings.Contains(err.Error(), "the path prefix /_liar/ is reserved for liar's own endpoints")):
				t.Fatalf("Load(%s) = %v, want the reserved prefix named", tt.pattern, err)
			case !tt.reserved && err != nil:
				t.Fatalf("Load(%s) = %v, want it to load", tt.pattern, err)
			}
		})
	}
}
