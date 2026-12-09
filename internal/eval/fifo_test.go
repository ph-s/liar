//go:build unix

package eval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// stalledImport creates a FIFO that nobody writes. Opening it to read blocks,
// as a read from a filesystem that stopped answering does. Cleanup opens it to
// write and closes it, which ends any read that is still waiting.
func stalledImport(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	t.Cleanup(func() {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
	})
	return path
}

// An import whose read stalls is stopped at the deadline like any evaluation,
// and not when the read ends. The VM then serves the next call. That includes
// the stalled read's own import, once it can be read.
func TestATimeoutStopsAStalledImport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stalledImport(t, dir, "stalled.json")
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `{
  '/stalled': { GET(req): { body: import 'stalled.json' } },
  '/ok': { GET(req): { body: import 'ok.json' } },
}`)
	testutil.WriteFile(t, filepath.Join(dir, "ok.json"), `"ok"`)
	v, err := New(Options{RouterPath: router})
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	start := time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, err := v.EvaluateRoute(ctx, Call{Pattern: "/stalled", Method: "GET", Req: Request{Method: "GET"}})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want the deadline's own error", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("returned after %s, want at the 50ms deadline", elapsed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still evaluating 5 s after a 50ms deadline: the stalled read was waited out")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := v.EvaluateRoute(ctx, Call{Pattern: "/ok", Method: "GET", Req: Request{Method: "GET"}})
	if err != nil || testutil.CanonicalJSON(t, out) != `{"body":"ok"}` {
		t.Fatalf("the next call on the VM: %s, %v", out, err)
	}
}
