package eval

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// TestHookLayoutOK pins the assumption that the unsafe write in installInterrupt
// depends on, against the pinned go-jsonnet version (go.mod). If a later bump
// moves or reshapes EvalHook, this test fails in CI. Without it, production
// would refuse every timeout, or the unsafe write would run against a layout
// that nobody checked.
func TestHookLayoutOK(t *testing.T) {
	t.Parallel()
	if !hookLayoutOK() {
		t.Fatal("hookLayoutOK() = false for the pinned go-jsonnet version; installInterrupt's assumption about EvalHook's layout no longer holds")
	}
}

// TestEvaluateRouteStoppedByTimeout is the central claim behind --timeout. The
// interrupt really stops the evaluation. '/forever' (rails.jsonnet) would run for
// minutes on its own. If this test passes and returns well under that, the
// deadline stopped the evaluation, and the evaluation did not race the deadline
// to a fast finish.
func TestEvaluateRouteStoppedByTimeout(t *testing.T) {
	v := vmFor(t, "rails.jsonnet")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := v.EvaluateRoute(ctx, Call{Pattern: "/forever", Method: "GET", Req: Request{Method: "GET"}})
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if _, ok := errors.AsType[*Error](err); ok {
		t.Fatalf("err is *eval.Error (%v), want the raw context error: a timeout is not Jsonnet's own output", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("took %s to return after a 20ms timeout; the interrupt did not stop the evaluation", elapsed)
	}
}

// TestEvaluateStoppedByTimeout is the same claim for EvaluateWith, the path of
// `liar eval`, which does not go through evalSnippet.
func TestEvaluateStoppedByTimeout(t *testing.T) {
	v, err := New(Options{RouterPath: testutil.Root(t, "testdata/eval/forever.jsonnet")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err = v.EvaluateWith(ctx, nil)
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("took %s to return after a 20ms timeout; the interrupt did not stop the evaluation", elapsed)
	}
}

// TestAlreadyCanceledContextStopsBeforeStarting proves that a context that is
// already done arms the interrupt in the same way as a live deadline. The hook
// checks stop on the very first node, so the evaluation never gets underway.
func TestAlreadyCanceledContextStopsBeforeStarting(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "rails.jsonnet")

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // done before EvaluateRoute is even called

	_, err := v.EvaluateRoute(ctx, Call{Pattern: "/forever", Method: "GET", Req: Request{Method: "GET"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// TestVMIsReusableAfterATimeout proves that a VM that was just interrupted
// evaluates correctly afterwards. The point of stopping an evaluation instead of
// abandoning it is that the VM goes back to the pool and stays usable.
func TestVMIsReusableAfterATimeout(t *testing.T) {
	v := vmFor(t, "rails.jsonnet")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := v.EvaluateRoute(ctx, Call{Pattern: "/forever", Method: "GET", Req: Request{Method: "GET"}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("setup: err = %v, want context.DeadlineExceeded", err)
	}

	got, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/fast", Method: "GET", Req: Request{Method: "GET"}})
	if err != nil {
		t.Fatalf("EvaluateRoute after a timeout: %v", err)
	}
	if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(`{"body":{"ok":true}}`)) {
		t.Fatalf("got %s, want the /fast body: the VM must still work after being interrupted", got)
	}
}

// TestInterruptedImportIsNotPoisoned proves a claim about go-jsonnet's
// cachedThunk (thunks.go). The thunk remembers a value only after forcing it
// succeeds. So if a route is interrupted while it forces an import, the import's
// thunk stays intact for the next request that reads it.
func TestInterruptedImportIsNotPoisoned(t *testing.T) {
	v := vmFor(t, "imports-slow.jsonnet")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := v.EvaluateRoute(ctx, Call{Pattern: "/import-slow", Method: "GET", Req: Request{Method: "GET"}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("setup: err = %v, want context.DeadlineExceeded", err)
	}

	got, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/import-slow", Method: "GET", Req: Request{Method: "GET"}})
	if err != nil {
		t.Fatalf("EvaluateRoute after the import's thunk was interrupted mid-force: %v", err)
	}
	if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(`{"body":{"sum":200200000}}`)) {
		t.Fatalf("got %s, want the import's real value, not a poisoned cache", got)
	}
}

// TestLoadIsStoppedByTimeout is the claim of --timeout for a load. The route
// table and the initial store are the author's top-level code, and a deadline
// stops them in the same way as it stops a route.
func TestLoadIsStoppedByTimeout(t *testing.T) {
	tests := []struct {
		name, router string
		load         func(*VM, context.Context) error
	}{
		{"route table", "load-forever.jsonnet", func(v *VM, ctx context.Context) error { _, err := v.RouteTable(ctx); return err }},
		{"initial store", "store-forever.jsonnet", func(v *VM, ctx context.Context) error { _, err := v.InitialStore(ctx); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := vmFor(t, tt.router)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()

			start := time.Now()
			err := tt.load(v, ctx)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("err = %v, want context.DeadlineExceeded", err)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("took %s to return after a 20ms timeout", elapsed)
			}
		})
	}
}

// TestNoHookRefusesOnlyATimeout proves what happens when the layout check fails.
// A VM is still built and evaluates, without a bound or bounded only by
// cancellation. An evaluation with a deadline that it could not be stopped at is
// refused before it starts, as a failure of liar itself.
func TestNoHookRefusesOnlyATimeout(t *testing.T) {
	saved := hookLayoutOK
	hookLayoutOK = func() bool { return false }
	t.Cleanup(func() { hookLayoutOK = saved })

	v := vmFor(t, "rails.jsonnet")
	if v.interrupt != nil {
		t.Fatal("the hook was installed through a layout that failed the check")
	}
	cancelOnly := t.Context()
	deadline, cancelDeadline := context.WithTimeout(context.Background(), time.Hour)
	defer cancelDeadline()

	tests := []struct {
		name    string
		ctx     context.Context
		refused bool
	}{
		{"no bound", context.Background(), false},
		{"cancellation only, as a request's", cancelOnly, false},
		{"a deadline", deadline, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := v.EvaluateRoute(tt.ctx, Call{Pattern: "/fast", Method: "GET", Req: Request{Method: "GET"}})
			if tt.refused {
				var internal *InternalError
				if !errors.As(err, &internal) || !errors.Is(err, errNoInterrupt.Err) {
					t.Fatalf("err = %v (%T), want the refusal as an *InternalError", err, err)
				}
				if _, err := v.RouteTable(tt.ctx); !errors.Is(err, errNoInterrupt.Err) {
					t.Fatalf("RouteTable err = %v, want the refusal", err)
				}
				return
			}
			if err != nil || len(got) == 0 {
				t.Fatalf("EvaluateRoute = %s, %v; want the route's answer", got, err)
			}
		})
	}
}
