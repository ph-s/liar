package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
)

// A route that calls http.reject says the request is wrong, on purpose. liar
// answers it as it answers a config error, a 500 with Jsonnet's text verbatim,
// under its own marker, so a test tells "the component sent the wrong thing"
// from "the mock is broken". Every other failure, the same text included,
// stays a config error.
func TestRejectionHasAMarkerOfItsOwn(t *testing.T) {
	t.Parallel()
	// One evaluator, and every case twice: go-jsonnet keeps what a value
	// route evaluated to for the life of the VM, and a rejection must not
	// turn into a config error on the second request that reaches it.
	s := newTestServer(t, "rejected.jsonnet", Options{VMs: 1, ErrOut: io.Discard})
	tests := []struct {
		name     string
		target   string
		status   int
		tag      marker
		bodyHead string
	}{
		{"reject in an assert", "/assert-reject", 500, tagRejected, "RUNTIME ERROR: qty: must be positive\n"},
		{"the assert holds", "/assert-reject?ok=yes", 201, "", ""},
		{"reject in an else", "/if-reject", 500, tagRejected, "RUNTIME ERROR: qty: must be positive\n"},
		{"reject in a shared helper", "/helper-reject", 500, tagRejected, "RUNTIME ERROR: header Idempotency-Key: missing\n"},
		{"reject as a route's value", "/value-reject", 500, tagRejected, "RUNTIME ERROR: nothing may be read here\n"},
		{"an assert with the same text", "/assert", 500, tagConfigError, "RUNTIME ERROR: qty: must be positive\n"},
		{"an assert with no text", "/assert-bare", 500, tagConfigError, "RUNTIME ERROR: Assertion failed\n"},
		{"an error with the same text", "/error", 500, tagConfigError, "RUNTIME ERROR: qty: must be positive\n"},
		{"a field of null", "/field-of-null", 500, tagConfigError, "RUNTIME ERROR: Value non indexable"},
		{"a message that is not a string", "/reject-not-a-string", 500, tagConfigError,
			"RUNTIME ERROR: std.native('http.reject'): message must be a string, got object\n"},
		{"a message that fails", "/reject-message-fails", 500, tagConfigError, "RUNTIME ERROR: Field does not exist: qty\n"},
		{"the route's own 500", "/own-500", 500, "", "RUNTIME ERROR: qty: must be positive\n"},
	}
	for _, tt := range append(tests, tests...) {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, s, "GET", tt.target, "")
			if w.Code != tt.status || marker(w.Header().Get(LiarHeader)) != tt.tag {
				t.Fatalf("%d %s=%q, want %d %q: %s", w.Code, LiarHeader, w.Header().Get(LiarHeader), tt.status, tt.tag, w.Body)
			}
			if !strings.HasPrefix(w.Body.String(), tt.bodyHead) {
				t.Errorf("body = %q, want it to start %q", w.Body, tt.bodyHead)
			}
			if tt.tag != "" && w.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
				t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", w.Header().Get("Content-Type"))
			}
		})
	}
}

func TestRejectionAtLoadIsAConfigError(t *testing.T) {
	t.Parallel()
	s := New(Options{Eval: eval.Options{RouterPath: fixtureDir + "rejected-at-load.jsonnet"}, ErrOut: io.Discard})
	if s.LoadError() == nil {
		t.Fatal("the router loaded, want a load error")
	}
	w := do(t, s, "GET", "/anything", "")
	if w.Code != http.StatusInternalServerError || marker(w.Header().Get(LiarHeader)) != tagConfigError {
		t.Fatalf("%d %s=%q, want 500 %q: %s", w.Code, LiarHeader, w.Header().Get(LiarHeader), tagConfigError, w.Body)
	}
	if !strings.HasPrefix(w.Body.String(), "RUNTIME ERROR: no request yet\n") {
		t.Errorf("body = %q, want Jsonnet's error", w.Body)
	}
}
