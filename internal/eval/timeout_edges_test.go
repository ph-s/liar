package eval

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// blockingStore is data whose rows block until release is closed, so a native
// call on it blocks. No store that liar serves from does this, because the
// snapshot is in memory.
type blockingStore struct {
	fakeStore
	release chan struct{}
}

func (b *blockingStore) Rows(string) ([]any, bool) {
	<-b.release
	return []any{}, true
}

// The interrupt is checked between Jsonnet nodes, and a native call is one
// node. A native that blocks past the deadline therefore holds the evaluation
// until the native returns. The evaluation then stops at the next node and does
// not run to its end. The VM then serves the next call.
func TestATimeoutWaitsOutABlockedNative(t *testing.T) {
	t.Parallel()
	router := filepath.Join(t.TempDir(), "liar.jsonnet")
	testutil.WriteFile(t, router, `{
  // The native first, then work that runs past any deadline if it is not
  // stopped: an array manifests in order, an object's fields would not.
  '/x': { GET(req): { body: [std.native('store.rows')('things'), std.foldl(function(a, b) a + b, std.range(1, 3000000), 0)] } },
  '/ok': { GET: { body: 'ok' } },
}`)
	v, err := New(Options{RouterPath: router})
	if err != nil {
		t.Fatal(err)
	}
	const blocked = 300 * time.Millisecond
	store := &blockingStore{release: make(chan struct{})}
	// start is taken before the timer starts: taken after it, the native could return less than
	// blocked after start, and a fast runner did, at 299.47ms.
	start := time.Now()
	time.AfterFunc(blocked, func() { close(store.release) })

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err = v.EvaluateRoute(ctx, Call{Pattern: "/x", Method: "GET", Req: Request{Method: "GET"}, Store: store})
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline's own error", err)
	}
	if elapsed < blocked || elapsed > blocked+time.Second {
		t.Fatalf("returned after %s; want just after the native's %s", elapsed, blocked)
	}

	out, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/ok", Method: "GET", Req: Request{Method: "GET"}})
	if err != nil || testutil.CanonicalJSON(t, out) != `{"body":"ok"}` {
		t.Fatalf("the next call on the VM: %s, %v", out, err)
	}
}
