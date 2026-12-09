//go:build unix

package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// stalledImport creates a FIFO that nobody writes to. A read waits on it as it
// would on a filesystem that stopped answering. Cleanup ends any read that is
// still waiting.
func stalledImport(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	t.Cleanup(func() {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
	})
}

// A route whose import stalls is a 504 at --timeout, and its VM goes back to
// the pool. With one VM, the next request is answered.
func TestAStalledImportIsATimeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stalledImport(t, filepath.Join(dir, "stalled.json"))
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `{
  '/stalled': { GET(req): { body: import 'stalled.json' } },
  '/ok': { GET: { body: 'ok' } },
}`)
	s := New(Options{Eval: eval.Options{RouterPath: router}, VMs: 1, Timeout: 50 * time.Millisecond, ErrOut: io.Discard})
	if err := s.LoadError(); err != nil {
		t.Fatal(err)
	}
	answered := func(target string) int {
		done := make(chan int, 1)
		go func() { done <- do(t, s, "GET", target, "").Code }()
		select {
		case code := <-done:
			return code
		case <-time.After(5 * time.Second):
			t.Fatalf("GET %s: no answer 5 s after a 50ms timeout", target)
			return 0
		}
	}
	if code := answered("/stalled"); code != http.StatusGatewayTimeout {
		t.Fatalf("GET /stalled = %d, want 504", code)
	}
	if code := answered("/ok"); code != http.StatusOK {
		t.Fatalf("GET /ok after it = %d, want 200 from the one VM", code)
	}
}

// A load that reaches a stalled import also ends at --timeout, although nothing
// forces the import. To find what to watch, liar reads every file that the
// router names.
func TestALoadWithAStalledImportEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stalledImport(t, filepath.Join(dir, "stalled.json"))
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `local unused = import 'stalled.json'; { '/ok': { GET: { body: 'ok' } } }`)
	done := make(chan *Server, 1)
	go func() {
		done <- New(Options{Eval: eval.Options{RouterPath: router}, Timeout: 50 * time.Millisecond, ErrOut: io.Discard})
	}()
	select {
	case s := <-done:
		if code := do(t, s, "GET", "/ok", "").Code; code != http.StatusOK {
			t.Fatalf("GET /ok = %d, want 200", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the load was still running 5 s after a 50ms timeout")
	}
}
