package main

import (
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// TestCheckOnError checks that liar finds a broken onError:: at load. liar
// check prints a warning and exits 3. A good onError:: is silent. The MCP routes
// tool reports the same warnings, and reports the router as not valid when the
// CLI exits non-zero.
func TestCheckOnError(t *testing.T) {
	tests := []struct {
		router     string
		wantCode   int
		wantStderr string
	}{
		{"on-error.jsonnet", 0, ""},
		{"on-error-raises.jsonnet", 3, "liar: warning: the router's onError:: raised an error for a sample bad-request error, so liar answers one with its own body:\nRUNTIME ERROR: no shape for bad-request\n"},
		{"on-error-wrong-shape.jsonnet", 3, "liar: warning: for a sample not-found error, onError:: must return { body, headers }; liar's own answer has no code, message, so liar answers one with its own body\n"},
		{"on-error-not-function.jsonnet", 3, "liar: warning: the hidden `onError::` field must be a function of liar's error, got object, so liar answers with its own body\n"},
	}
	for _, tt := range tests {
		t.Run(tt.router, func(t *testing.T) {
			router := testutil.Root(t, "testdata/routers/"+tt.router)
			_, stderr, code := run(t, "check", router)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\n%s", code, tt.wantCode, stderr)
			}
			if tt.wantStderr == "" && stderr != "" || !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("stderr:\n%s\nwant %q", stderr, tt.wantStderr)
			}

			s := startMCP(t, router, "-q")
			out, res := s.routes(t)
			if res.IsError {
				t.Fatalf("routes tool: isError for a router that loads")
			}
			if got := prefixed(out.Warnings); got != stderr {
				t.Errorf("routes tool warnings, as the CLI prints them:\n%s\nliar check:\n%s", got, stderr)
			}
			if out.Valid != (code == 0) {
				t.Errorf("routes tool valid = %v, liar check exit %d", out.Valid, code)
			}
		})
	}
}
