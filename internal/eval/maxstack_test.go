package eval

import (
	"context"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// TestMaxStack checks three things. The 500-frame default of go-jsonnet
// already bounds runaway recursion. Options.MaxStack lets a router that
// recurses deeply on purpose raise the limit. A value of 0 leaves the default
// alone and does not mean "no frames".
func TestMaxStack(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		maxStack int
		pattern  string
		wantErr  string // a substring; empty means the evaluation must succeed
		wantBody string // JSON; checked only if wantErr is empty
	}{
		{
			name:     "the default bounds infinite recursion",
			maxStack: 0,
			pattern:  "/runaway",
			wantErr:  "max stack frames exceeded.",
		},
		{
			name:     "a lower cap bounds a finite-but-deep recursion sooner",
			maxStack: 20,
			pattern:  "/deep",
			wantErr:  "max stack frames exceeded.",
		},
		{
			name:     "the default rejects a 1000-deep recursion",
			maxStack: 0,
			pattern:  "/deep",
			wantErr:  "max stack frames exceeded.",
		},
		{
			name:     "a raised cap lets the same recursion through",
			maxStack: 2000,
			pattern:  "/deep",
			wantBody: `{"body":{"n":500500}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := New(Options{RouterPath: testdataDir + "rails.jsonnet", MaxStack: tt.maxStack})
			if err != nil {
				t.Fatalf("New(): %v", err)
			}
			got, err := v.EvaluateRoute(context.Background(), Call{Pattern: tt.pattern, Method: "GET", Req: Request{Method: "GET"}})

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("EvaluateRoute() succeeded, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("EvaluateRoute() error = %q, want substring %q", err.Error(), tt.wantErr)
				}
				// The Jsonnet error is passed through verbatim. It still
				// names the file and line where the recursion is.
				if !strings.Contains(err.Error(), "rails.jsonnet:") {
					t.Fatalf("EvaluateRoute() error = %q, want it to name rails.jsonnet", err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("EvaluateRoute(): %v", err)
			}
			if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(tt.wantBody)) {
				t.Fatalf("EvaluateRoute() = %s, want %s", got, tt.wantBody)
			}
		})
	}
}
