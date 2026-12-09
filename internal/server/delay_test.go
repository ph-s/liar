package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// TestDelayWaitsAfterEvaluation checks the main claim of `delay`. The `delay`
// of a route holds the response back for at least that long. The body that the
// route declared still arrives after the wait is over.
func TestDelayWaitsAfterEvaluation(t *testing.T) {
	// The clock of a bubble moves only when every goroutine in it is waiting.
	// The delay is therefore measured exactly and costs no real time.
	synctest.Test(t, func(t *testing.T) {
		s := newTestServer(t, "envelope.jsonnet", Options{})

		start := time.Now()
		w := do(t, s, "GET", "/delayed?ms=50", "")
		elapsed := time.Since(start)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
		}
		if elapsed < 50*time.Millisecond {
			t.Fatalf("elapsed = %s, want at least 50ms", elapsed)
		}
		if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"ok":true}`; got != want {
			t.Fatalf("body = %s, want %s", got, want)
		}
	})
}

// TestDelayReleasesTheVMBeforeWaiting proves that the wait happens after
// evaluate has put the VM back (server.go's serve, after render). With a single
// VM in the pool, a second request to another route finishes well before the
// delay of the first request is up.
func TestDelayReleasesTheVMBeforeWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newTestServer(t, "envelope.jsonnet", Options{VMs: 1})

		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- do(t, s, "GET", "/delayed?ms=200", "") }()
		// Wait returns when the request above is parked on its delay timer.
		// That is the only thing left to wait for, because its evaluation is
		// over.
		synctest.Wait()

		start := time.Now()
		w := do(t, s, "GET", "/static", "")
		elapsed := time.Since(start)

		if w.Code != http.StatusOK {
			t.Fatalf("/static status = %d, want 200: %s", w.Code, w.Body.String())
		}
		// The clock stands still while /static runs. Any wait for the VM would
		// end only with the 200 ms timer, and it shows here.
		if elapsed >= 100*time.Millisecond {
			t.Fatalf("/static took %s, want well under the /delayed route's 200ms: the VM was not released before the wait", elapsed)
		}

		delayed := <-done
		if delayed.Code != http.StatusOK {
			t.Fatalf("/delayed status = %d, want 200: %s", delayed.Code, delayed.Body.String())
		}
	})
}

// TestDelayEndsOnClientCancel proves that a client that gives up during the
// wait gets ServeHTTP back promptly, with nothing written. The blocking Get of
// the pool already behaves in the same way (see tap_test.go's
// TestTapRecordsAClientThatWentAway).
func TestDelayEndsOnClientCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newTestServer(t, "envelope.jsonnet", Options{})

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		r := httptest.NewRequest("GET", "/delayed?ms=5000", nil).WithContext(ctx)
		w := httptest.NewRecorder()

		start := time.Now()
		s.ServeHTTP(w, r)
		elapsed := time.Since(start)

		if elapsed >= time.Second {
			t.Fatalf("elapsed = %s, want well under the route's 5s delay", elapsed)
		}
		// httptest.ResponseRecorder.Code defaults to 200 even if nothing was
		// ever written, as the doc comment of net/http/httptest says. An empty
		// body, with no Write and no WriteHeader, is therefore what proves that
		// serve returned without answering. tap_test.go's
		// TestTapRecordsAClientThatWentAway makes the same claim through the
		// status field of the real recorder.
		if w.Body.Len() != 0 {
			t.Fatalf("body = %q, want nothing written", w.Body.String())
		}
	})
}
