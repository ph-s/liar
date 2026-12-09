package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
)

// TestAStaticRouteThatReadsWhatChangesIsAConfigError checks the error for a
// static route that reads data that can change. A static route is built once
// per evaluator and kept. If it read the written data, or a clock that moves,
// it would answer every later request with what it read first. So it is a
// config error on its first request and on every request after. The same reads
// in a function are served.
func TestAStaticRouteThatReadsWhatChangesIsAConfigError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		clock  eval.Clock
		target string
		want   int
		says   string
	}{
		{"a static route over the store", eval.Clock{}, "/users", http.StatusInternalServerError, "reads the written data"},
		{"the same read in a function", eval.Clock{}, "/users-now", http.StatusOK, ""},
		{"a static route over the real clock", eval.RealClock(), "/stamp", http.StatusInternalServerError, "reads the clock, which --clock real moves"},
		{"the real clock in a function", eval.RealClock(), "/stamp-now", http.StatusOK, ""},
		{"a static route over a frozen clock", eval.Clock{}, "/stamp", http.StatusOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Use one evaluator, so the second request lands where the first
			// built the value.
			s := newTestServer(t, "static-reads.jsonnet", Options{VMs: 1, Eval: eval.Options{Clock: tt.clock}, ErrOut: io.Discard})
			for i := range 2 {
				w := do(t, s, "GET", tt.target, "")
				if w.Code != tt.want {
					t.Fatalf("request %d: status = %d, want %d; body %s", i+1, w.Code, tt.want, w.Body)
				}
				if tt.says == "" {
					continue
				}
				if got := w.Header().Get(LiarHeader); got != string(tagConfigError) {
					t.Errorf("request %d: %s = %q, want %q", i+1, LiarHeader, got, tagConfigError)
				}
				for _, want := range []string{"route GET " + tt.target + " is a value", tt.says, "write it as a function, GET(req)"} {
					if !strings.Contains(w.Body.String(), want) {
						t.Errorf("request %d: body %q lacks %q", i+1, w.Body, want)
					}
				}
			}
		})
	}
}

// TestAStaticRouteOverTheStoreNeverAnswersStaleData checks what a static route
// over the store would have hidden. A write comes first. The read after it must
// not answer with the data as it was before the write.
func TestAStaticRouteOverTheStoreNeverAnswersStaleData(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "static-reads.jsonnet", Options{VMs: 1, ErrOut: io.Discard})
	if w := do(t, s, "GET", "/users", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("first read: status = %d, want 500", w.Code)
	}
	if w := doStep(t, s, step{method: "POST", target: "/users", body: `{"id":2}`}); w.Code != http.StatusCreated {
		t.Fatalf("write: status = %d, want 201; body %s", w.Code, w.Body)
	}
	if w := do(t, s, "GET", "/users", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("read after the write: status = %d, want 500; body %s", w.Code, w.Body)
	}
}

// TestStrictEndsOnAStaticRouteThatReadsTheStore checks that, under --strict,
// the first such error ends the server, as any config error does.
func TestStrictEndsOnAStaticRouteThatReadsTheStore(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "static-reads.jsonnet", Options{Strict: true, VMs: 1, ErrOut: io.Discard})
	if w := do(t, s, "GET", "/users", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if err := recvConfigError(t, s); err == nil {
		t.Fatal("ConfigErrors() did not fire under --strict")
	}
}
