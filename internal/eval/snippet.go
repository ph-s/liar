package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// jsonString returns s as a JSON string literal, which is always valid Jsonnet
// string syntax. Go values such as paths, patterns and method names go into a
// generated Jsonnet snippet this way, with no hand-written escaping.
//
// json.Marshal of a string cannot fail. It replaces invalid UTF-8 with U+FFFD
// and does not refuse it.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// notJsonnetPrefix starts the text that go-jsonnet's error formatter gives to
// any error that is neither a runtime error nor a static one. That covers a
// panic that go-jsonnet recovered ("(CRASH) ..." with a Go stack) and any
// other failure inside go-jsonnet.
const notJsonnetPrefix = "INTERNAL ERROR: "

// evalRaw evaluates one generated or root snippet under the deadline of ctx. It
// returns the manifested JSON verbatim.
//
// A context error that interrupted the evaluation (guard, interrupt.go) is
// returned as it is. It is not Jsonnet's own output, so it must not be wrapped
// in *Error or printed as a verbatim trace. A panic that go-jsonnet recovered
// is liar's fault and not the router's, so evalRaw returns *InternalError. It
// checks the context first to tell the two apart, because the interrupt
// travels through the same recover.
func (v *VM) evalRaw(ctx context.Context, name, snippet string) (json.RawMessage, error) {
	finish, err := v.guard(ctx)
	if err != nil {
		return nil, err
	}
	// The formatter keeps the last error so evalRaw can read its hint. It is
	// cleared afterwards, so a VM back in the pool holds nothing from a failed
	// evaluation.
	v.errs.last = nil
	defer func() { v.errs.last = nil }()
	out, evalErr := v.vm.EvaluateAnonymousSnippet(name, snippet)
	if err := finish(evalErr); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, err
		}
		if strings.HasPrefix(err.Error(), notJsonnetPrefix) {
			return nil, &InternalError{Err: err}
		}
		return nil, &Error{Msg: err.Error(), Hint: v.errs.hintFor()}
	}
	return json.RawMessage(out), nil
}

// evalSnippet evaluates one generated snippet and decodes its manifested JSON
// into out. name is what Jsonnet prints in an error trace. It identifies the
// internal snippet and does not pose as a file the user wrote.
//
// RouteTable and EvaluateRoute share it. They differ only in the snippet they
// build, the shape they decode and the ctx they pass.
func (v *VM) evalSnippet(ctx context.Context, name, snippet, describe string, out any) error {
	raw, err := v.evalRaw(ctx, name, snippet)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &InternalError{Err: fmt.Errorf("decoding %s: %w", describe, err)}
	}
	return nil
}
