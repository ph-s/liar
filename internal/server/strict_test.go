package server

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
)

// --strict makes a config error terminal. The server still serves the error
// verbatim and marks it. It also reports the first error on ConfigErrors, so
// the run loop can exit nonzero. This covers what a check of LoadError at
// startup cannot see, such as a route that fails only when a request forces it.

// recvConfigError waits briefly for a value on s.ConfigErrors. It returns nil if
// none arrives.
func recvConfigError(t *testing.T, s *Server) error {
	t.Helper()
	select {
	case err := <-s.ConfigErrors():
		return err
	case <-time.After(time.Second):
		return nil
	}
}

func TestStrictReportsAPerRequestConfigError(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{Strict: true, ErrOut: io.Discard})

	w := do(t, s, "GET", "/boom", "")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if w.Header().Get(LiarHeader) != string(tagConfigError) {
		t.Fatalf("%s = %q, want %q", LiarHeader, w.Header().Get(LiarHeader), tagConfigError)
	}
	if err := recvConfigError(t, s); err == nil {
		t.Fatal("ConfigErrors() did not fire for a served config error under --strict")
	}
}

// TestStrictReportsARejection checks that a rejection ends the server under
// --strict, as a config error does, and that the caller can tell the two apart
// to exit with a code of its own.
func TestStrictReportsARejection(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		target   string
		tag      marker
		rejected bool
	}{
		{"/reject", tagRejected, true},
		{"/boom", tagConfigError, false},
	} {
		t.Run(tt.target, func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, "verbose.jsonnet", Options{Strict: true, ErrOut: io.Discard})
			w := do(t, s, "GET", tt.target, "")
			if w.Code != http.StatusInternalServerError || marker(w.Header().Get(LiarHeader)) != tt.tag {
				t.Fatalf("%d %s=%q, want 500 %q", w.Code, LiarHeader, w.Header().Get(LiarHeader), tt.tag)
			}
			err := recvConfigError(t, s)
			if err == nil {
				t.Fatal("ConfigErrors() did not fire under --strict")
			}
			if eval.Rejected(err) != tt.rejected {
				t.Errorf("eval.Rejected = %v, want %v", eval.Rejected(err), tt.rejected)
			}
		})
	}
}

func TestStrictIgnoresClientErrors(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{Strict: true, ErrOut: io.Discard})

	if w := do(t, s, "GET", "/ghost", ""); w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	select {
	case err := <-s.ConfigErrors():
		t.Fatalf("ConfigErrors() fired for a 404: %v", err)
	default: // the send, when there is one, is made before do returns
	}
}

func TestWithoutStrictNothingIsReported(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{ErrOut: io.Discard})

	do(t, s, "GET", "/boom", "")
	select {
	case err := <-s.ConfigErrors():
		t.Fatalf("ConfigErrors() fired without --strict: %v", err)
	default: // the send, when there is one, is made before do returns
	}
}

// TestStrictSecondConfigErrorDoesNotBlock checks that the send to ConfigErrors
// does not block. A second config error, while a shutdown is already pending,
// must not stall the request that hits it.
func TestStrictSecondConfigErrorDoesNotBlock(t *testing.T) {
	s := newTestServer(t, "envelope.jsonnet", Options{Strict: true, ErrOut: io.Discard})

	do(t, s, "GET", "/boom", "") // fills the buffer; nobody receives
	done := make(chan struct{})
	go func() {
		do(t, s, "GET", "/boom", "")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("a second config error blocked the request under --strict")
	}
}

// TestStrictReportsAStartupLoadError checks that a router that is broken at
// startup reports through the same channel on its first request. The command
// does not need this, because under --strict it fails at startup, but a caller
// that builds a Server directly does.
func TestStrictReportsAStartupLoadError(t *testing.T) {
	t.Parallel()
	s := New(Options{
		Eval:   eval.Options{RouterPath: fixtureDir + "bad-value.jsonnet"},
		Strict: true,
		ErrOut: io.Discard,
	})
	if s.LoadError() == nil {
		t.Fatal("LoadError() = nil, want the bad-value router's error")
	}

	w := do(t, s, "GET", "/nope", "")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if err := recvConfigError(t, s); err == nil {
		t.Fatal("ConfigErrors() did not fire for a startup load error under --strict")
	}
}
