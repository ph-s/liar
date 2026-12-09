package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

// busy reports whether every VM in the pool of s is out. It tries to take one
// for a moment. A test uses it to learn that a request is evaluating, without
// waiting a guessed time for the request to start.
func busy(s *Server) bool {
	pool := s.gen.Load().pool
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	vm, err := pool.Get(ctx)
	if err != nil {
		return true
	}
	pool.Put(vm)
	return false
}

// A client that hangs up stops the evaluation and frees its VM. With one VM,
// the next request would otherwise wait for a route that would run for minutes
// on behalf of nobody.
func TestClientHangupStopsTheEvaluation(t *testing.T) {
	s := newTestServer(t, "rails.jsonnet", Options{VMs: 1, Log: LogQuiet})

	ctx, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	gone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "/forever", nil).WithContext(ctx))
		gone <- w
	}()
	for !busy(s) {
		runtime.Gosched()
	}
	hangUp()

	next := make(chan *httptest.ResponseRecorder, 1)
	go func() { next <- do(t, s, "GET", "/fast", "") }()
	select {
	case w := <-next:
		if w.Code != http.StatusOK {
			t.Fatalf("/fast = %d %s, want 200", w.Code, w.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the next request is still waiting for the VM five seconds after the client hung up")
	}

	select {
	case w := <-gone:
		if w.Body.Len() != 0 {
			t.Fatalf("the abandoned request was answered %q, want nothing written to a client that is gone", w.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the abandoned request never returned")
	}
}

// A client that hangs up is not a timeout. It gets neither the 504 nor the
// timeout line. Either would report a route as slow when nobody waited for it.
func TestClientHangupIsNotATimeout(t *testing.T) {
	var log lockedBuffer
	s := newTestServer(t, "rails.jsonnet", Options{VMs: 1, Timeout: time.Minute, ErrOut: &log})

	ctx, hangUp := context.WithCancel(context.Background())
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "/forever", nil).WithContext(ctx))
		done <- w
	}()
	for !busy(s) {
		runtime.Gosched()
	}
	hangUp()

	select {
	case w := <-done:
		if w.Header().Get(LiarHeader) != "" || w.Body.Len() != 0 {
			t.Fatalf("answered %q with %s: %s, want nothing", w.Body, LiarHeader, w.Header().Get(LiarHeader))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the abandoned request never returned")
	}
	if got := log.String(); strings.Contains(got, "exceeded") {
		t.Fatalf("log = %q, want no timeout line for a client that left", got)
	}
}
