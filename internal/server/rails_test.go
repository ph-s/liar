package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

func TestEvaluationTimeoutReturns504(t *testing.T) {
	s := newRouteTimeoutServer(t, "rails.jsonnet", Options{VMs: 2, ErrOut: io.Discard}, 20*time.Millisecond)

	w := do(t, s, "GET", "/slow", "")

	if w.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q, want application/problem+json", ct)
	}
	if !strings.Contains(w.Body.String(), `"title":"Gateway Timeout"`) {
		t.Fatalf("504 body = %q, want a Problem Details object", w.Body.String())
	}
}

// TestTimeoutStopsTheEvaluation checks the central claim of --timeout. A
// timed-out evaluation is stopped, not just abandoned. Its VM is free again
// as soon as evaluate returns. It is not free only after about 0.35s, when
// '/slow' would have finished on its own. It is also not lost for good, as
// '/forever' would be if the interrupt never fired. The pool has a single VM,
// so the second request gets a 200 only if the VM of the first request has
// already come back.
func TestTimeoutStopsTheEvaluation(t *testing.T) {
	s := newRouteTimeoutServer(t, "rails.jsonnet", Options{VMs: 1, ErrOut: io.Discard}, 50*time.Millisecond)

	if w := do(t, s, "GET", "/forever", ""); w.Code != http.StatusGatewayTimeout {
		t.Fatalf("/forever status = %d, want 504: %s", w.Code, w.Body.String())
	}
	if w := do(t, s, "GET", "/fast", ""); w.Code != http.StatusOK {
		t.Fatalf("/fast status = %d, want 200 right after the timeout: %s", w.Code, w.Body.String())
	}
}

// TestConcurrentRequestsUnaffectedByAStoppedEvaluation is meaningless without
// -race and decisive with it. It checks that under concurrent load, a VM whose
// evaluation was just stopped is never handed to another request until
// evaluate has returned it.
func TestConcurrentRequestsUnaffectedByAStoppedEvaluation(t *testing.T) {
	s := newRouteTimeoutServer(t, "rails.jsonnet", Options{VMs: 4, ErrOut: io.Discard}, 50*time.Millisecond)

	if w := do(t, s, "GET", "/forever", ""); w.Code != http.StatusGatewayTimeout {
		t.Fatalf("/forever status = %d, want 504", w.Code)
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("GET", "/fast", nil))
			if w.Code != http.StatusOK {
				t.Errorf("/fast status = %d, want 200", w.Code)
			}
		})
	}
	wg.Wait()
}

// TestInfiniteRecursionIs500NotTimeout checks that runaway recursion gets a
// fast verbatim 500, never a 504. The 500-frame cap of go-jsonnet stops it.
func TestInfiniteRecursionIs500NotTimeout(t *testing.T) {
	buf := &bytes.Buffer{}
	s := newTestServer(t, "rails.jsonnet", Options{Timeout: 5 * time.Second, ErrOut: buf})

	w := do(t, s, "GET", "/runaway", "")

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain", ct)
	}
	if !strings.Contains(w.Body.String(), "max stack frames exceeded.") {
		t.Fatalf("body = %q, want the verbatim Jsonnet error", w.Body.String())
	}
	// The 500 body and the copy on stderr are the same bytes: the error is
	// passed through verbatim.
	if !strings.Contains(buf.String(), w.Body.String()) {
		t.Fatalf("stderr = %q does not contain the response body %q", buf.String(), w.Body.String())
	}
}

// TestTimeoutPathAndDirectPathAgree pins the two branches of evaluate to the
// same behaviour on every happy path, so that they cannot drift apart.
func TestTimeoutPathAndDirectPathAgree(t *testing.T) {
	cases := []struct {
		path       string
		wantStatus int
		wantBody   string // canonicalised JSON; "" means do not check the body
	}{
		{"/static", 200, `{"ok":true}`},
		{"/status", 418, `{"teapot":true}`},
		{"/headers", 200, `{"ok":true}`},
		{"/json-string", 200, `"hi"`},
		{"/null-body", 200, `null`},
		{"/no-content", 204, ""},
		{"/reset-content", 205, ""},
	}

	for _, timeout := range []time.Duration{0, 5 * time.Second} {
		t.Run(timeout.String(), func(t *testing.T) {
			s := newTestServer(t, "envelope.jsonnet", Options{Timeout: timeout, ErrOut: io.Discard})
			for _, c := range cases {
				w := do(t, s, "GET", c.path, "")
				if w.Code != c.wantStatus {
					t.Fatalf("%s: status = %d, want %d: %s", c.path, w.Code, c.wantStatus, w.Body.String())
				}
				if c.wantBody == "" {
					continue
				}
				if got := testutil.CanonicalJSON(t, w.Body.Bytes()); got != testutil.CanonicalJSON(t, []byte(c.wantBody)) {
					t.Fatalf("%s: body = %s, want %s", c.path, got, c.wantBody)
				}
			}
		})
	}
}
