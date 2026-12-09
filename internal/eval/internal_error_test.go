package eval

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-jsonnet"
)

type panickingImporter struct{}

func (panickingImporter) Import(string, string) (jsonnet.Contents, string, error) {
	panic("kaboom")
}

// go-jsonnet turns a panic into an error whose text is "(CRASH) ..." followed
// by a Go stack. That is liar's failure and not the router's. It must not come
// back as *Error, which callers print verbatim as the author's Jsonnet trace.
func TestRecoveredPanicIsAnInternalError(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "valid.jsonnet")
	// An importer that panics. go-jsonnet turns a panic in a native function
	// into an ordinary runtime error. A panic from the interpreter's own call
	// into the importer reaches its last-resort recover instead.
	v.vm.Importer(panickingImporter{})

	_, err := v.evalRaw(context.Background(), "<test>", "import 'anything'")
	var internal *InternalError
	if !errors.As(err, &internal) {
		t.Fatalf("err = %T %v, want *InternalError", err, err)
	}
	var jsonnetErr *Error
	if errors.As(err, &jsonnetErr) {
		t.Fatalf("err is also an *Error: it would be printed as the router's own trace")
	}
	if !strings.Contains(err.Error(), "(CRASH) kaboom") {
		t.Fatalf("err = %q, want the recovered panic's own text kept for stderr", err)
	}

	// An ordinary Jsonnet failure on the same VM still counts as the router's.
	_, err = v.evalRaw(context.Background(), "<test>", "error 'mine'")
	if !errors.As(err, &jsonnetErr) || errors.As(err, &internal) {
		t.Fatalf("err = %T %v, want *Error for a Jsonnet error", err, err)
	}
}

// The timeout's interrupt also reaches the recover of go-jsonnet, as a panic.
// It is the context's error and never an internal one.
func TestInterruptIsNotAnInternalError(t *testing.T) {
	v := vmFor(t, "rails.jsonnet")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, err := v.EvaluateRoute(ctx, Call{Pattern: "/forever", Method: "GET", Req: Request{Method: "GET"}})
	var internal *InternalError
	if errors.As(err, &internal) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %T %v, want context.DeadlineExceeded and no *InternalError", err, err)
	}
}

// A request that cannot be encoded is a failure of liar and not of the route.
func TestRequestThatCannotBeEncodedIsAnInternalError(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "rails.jsonnet")
	_, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/fast", Method: "GET", Req: Request{Method: "GET", Body: make(chan int)}})
	var internal *InternalError
	if !errors.As(err, &internal) || !strings.Contains(err.Error(), "encoding request") {
		t.Fatalf("err = %T %v, want *InternalError naming the encoding", err, err)
	}
}
