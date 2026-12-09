package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/store"
)

// evaluate runs one route evaluation. s.timeout and the request both bound it.
// If a client hangs up, evaluate stops, because nobody is left to read the
// answer and the VM is one of a few. Either limit stops the evaluation through
// eval.VM's interrupt. So when evaluate returns, the VM is idle in both cases,
// and evaluate always puts it back in the pool.
//
// vms is the pool the VM was taken from. It is never re-read from the current
// generation, because a reload replaces the pool wholesale and a VM must go
// back to the pool it came from. A superseded pool that accepts one last Put
// is harmless.
//
// snap is the written data that this one evaluation reads. When -v or the tap
// is capturing, the trace goes to the request's capture. Both belong to this
// call alone: eval.Call drops them before the VM goes back.
func (s *Server) evaluate(ctx context.Context, vms *eval.Pool, vm *eval.VM, snap *store.Snapshot, call *routeCall) (json.RawMessage, error) {
	defer vms.Put(vm)

	c := eval.Call{Pattern: call.pattern, Method: call.method, Req: call.req, Store: snap}
	capture := captureOf(ctx)
	var trace *bytes.Buffer
	if capture != nil {
		// Evaluation is synchronous, so the buffer is complete once
		// EvaluateRoute returns.
		trace = &bytes.Buffer{}
		c.Trace = trace
	}

	evalCtx, cancel := eval.WithTimeout(ctx, s.timeout)
	defer cancel()

	raw, err := vm.EvaluateRoute(evalCtx, c)
	if capture != nil {
		capture.Trace = trace.Bytes()
	}
	if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		// The request's own context ended, not s.timeout's. The route was not
		// slow.
		return nil, errClientGone
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// This is a warning, so -q keeps it. A stopped evaluation is closer to
		// a config error than to traffic, and stderr is the only place it
		// shows.
		s.logWarn(fmt.Sprintf("%s %s exceeded %s and was stopped", call.method, call.pattern, s.timeout))
		return nil, errEvaluationTimeout
	}
	return raw, err
}
