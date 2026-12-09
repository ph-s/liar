package server

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
)

// TestInternalErrorIsNotAConfigError checks that a failure of liar's own is a
// 500 that says so, tagged internal-error. Its detail goes to stderr and not to
// the body, because the client must not read a Go stack as a mistake in the
// router it wrote. Under --strict it still ends the run, because a CI run must
// not pass over it.
func TestInternalErrorIsNotAConfigError(t *testing.T) {
	t.Parallel()
	const detail = "(CRASH) kaboom\ngoroutine 1 [running]:\nmain.main()"
	var errOut bytes.Buffer
	s := newTestServer(t, "envelope.jsonnet", Options{Strict: true, ErrOut: &errOut})

	w := httptest.NewRecorder()
	s.fail(w, httptest.NewRequest("GET", "/", nil), "", &eval.InternalError{Err: errors.New(detail)})

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	if got := w.Header().Get(LiarHeader); got != "internal-error" {
		t.Errorf("%s = %q, want internal-error", LiarHeader, got)
	}
	if body := w.Body.String(); strings.Contains(body, "CRASH") || strings.Contains(body, "goroutine") ||
		!strings.Contains(body, "bug in liar") {
		t.Errorf("body = %q, want a short note that it is a bug in liar, with none of the detail", body)
	}
	if !strings.Contains(errOut.String(), detail) {
		t.Errorf("stderr = %q, want the whole detail", errOut.String())
	}
	if err := recvConfigError(t, s); err == nil {
		t.Error("--strict did not shut down on an internal error")
	}
}

// TestJsonnetErrorStaysAConfigError checks that the router's own error stays
// the router's. It is passed through verbatim and tagged config-error.
func TestJsonnetErrorStaysAConfigError(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{ErrOut: &bytes.Buffer{}})
	w := httptest.NewRecorder()
	s.fail(w, httptest.NewRequest("GET", "/", nil), "", &eval.Error{Msg: "RUNTIME ERROR: mine"})
	if got := w.Header().Get(LiarHeader); got != string(tagConfigError) || w.Body.String() != "RUNTIME ERROR: mine" {
		t.Errorf("%s = %q, body %q, want config-error and the text verbatim", LiarHeader, got, w.Body.String())
	}
}
