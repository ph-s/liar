package eval

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"
)

// go-jsonnet has no cancellation. No Evaluate* method takes a context. EvalHook
// is the one hook that the interpreter calls on every node, and its fields are
// unexported (as of v0.22.0). This file installs a hook anyway, by writing
// through the memory that the exported EvalHook field occupies. A timeout can
// then stop an evaluation instead of leaving it running.
//
// The rejected alternative is to abandon a timed-out evaluation, count the
// leaked ones, and answer 503 past a limit. That is not safer, because an
// evaluation that never ends holds its VM forever. A public interrupt or a
// context-aware Evaluate in go-jsonnet would make this file unnecessary.
//
// The interpreter already calls a hook on every node. MakeVM seeds EvalHook.pre
// with func(i *interpreter, a ast.Node){} (go-jsonnet's vm.go), and the
// interpreter invokes that closure unconditionally. Overwriting the field with
// our own closure adds one atomic load to a call that already happens. It does
// not add a new call.
//
// Stopping is not free. The hook stops an evaluation by panicking. The panic
// unwinds into go-jsonnet's own recover in evaluateSnippet. That code formats it
// as "(CRASH) …" together with a full debug.Stack() of the interpreter's deep
// recursion, and guard's finish then discards the text in favor of ctx's error.
// Each interrupt pays for a stack trace that no one reads. Only an evaluation
// that is stopped pays this cost, and that is already the slow path.

// preHookFunc mirrors the type of EvalHook's unexported "pre" field,
// func(*interpreter, ast.Node). It replaces the unexported *interpreter
// parameter with unsafe.Pointer. A Go func value is always a single pointer to a
// closure record. *interpreter and unsafe.Pointer are both one machine word. So
// the interpreter calls a value of this type, written into the field's memory,
// exactly as it would call the real function, with the same argument registers
// and calling convention. hookLayoutOK checks this assumption before any write
// happens.
type preHookFunc func(unsafe.Pointer, ast.Node)

// hookLayoutOK reports whether jsonnet.EvalHook still has the shape that
// installInterrupt assumes. The first field must be named "pre", at offset 0,
// with a func type that takes two arguments, returns nothing, and has a pointer
// as its first parameter.
//
// The layout belongs to the go-jsonnet version that this binary was built
// against, never to a particular VM, so the result is computed once. If a later
// go-jsonnet moves or reshapes the field, guard refuses a timeout with
// errNoInterrupt instead of corrupting memory. It is a var so that a test can
// stand in a layout that fails the check.
var hookLayoutOK = sync.OnceValue(func() bool {
	t := reflect.TypeFor[jsonnet.EvalHook]()
	if t.Kind() != reflect.Struct || t.NumField() == 0 {
		return false
	}
	f := t.Field(0)
	if f.Name != "pre" || f.Offset != 0 {
		return false
	}
	ft := f.Type
	if ft.Kind() != reflect.Func || ft.NumIn() != 2 || ft.NumOut() != 0 {
		return false
	}
	if ft.In(0).Kind() != reflect.Pointer {
		return false
	}
	return ft.In(1) == reflect.TypeFor[ast.Node]()
})

// interruptRun is the state that one guarded evaluation shares between the
// request goroutine and the interpreter's goroutine. These are always the same
// goroutine, because one caller uses a VM at a time. The pre hook still runs deep
// inside go-jsonnet's call stack, in code that guard's caller does not control.
type interruptRun struct {
	stop  atomic.Bool // set by the AfterFunc that guard registers, read by the hook
	fired atomic.Bool // set by the hook just before it panics, read by finish
}

// interruptState is one VM's install of the hook. Its cur field is the pointer
// that the hook closure reads on every node, and guard swaps it in and out
// around each evaluation. It is nil between evaluations and whenever no
// deadline is in play, so the hook's fast path is one atomic load of a nil
// pointer. A VM built when hookLayoutOK fails has no interruptState at all.
type interruptState struct {
	cur atomic.Pointer[interruptRun]
}

// installInterrupt writes the pre hook into vm's EvalHook.pre field and returns
// the state that the hook reads. Call it at most once per *jsonnet.VM. A second
// call would replace the first hook's closure, and an evaluation that the first
// hook was guarding would then check the wrong state.
//
// Callers must check hookLayoutOK first. installInterrupt does not check it,
// because it must never run the unsafe write against a layout that nobody has
// verified.
func installInterrupt(vm *jsonnet.VM) *interruptState {
	st := &interruptState{}
	hook := preHookFunc(func(_ unsafe.Pointer, _ ast.Node) {
		run := st.cur.Load()
		if run == nil || !run.stop.Load() {
			return
		}
		run.fired.Store(true)
		// go-jsonnet's own evaluateSnippet (vm.go) recovers this panic, never
		// this package. By the time the panic unwinds past evalRaw and
		// evalSnippet, the interpreter has already turned it into a returned
		// error. guard's finish replaces that error with ctx's own error, so
		// the panic's value never surfaces.
		panic(errInterrupted)
	})
	// &vm.EvalHook is the address of the EvalHook struct, which is also the
	// address of its first field ("pre", at offset 0 per hookLayoutOK). Casting
	// that address to *preHookFunc and writing through it overwrites only "pre".
	// The "post" field is already a no-op (vm.go) and stays untouched.
	*(*preHookFunc)(unsafe.Pointer(&vm.EvalHook)) = hook
	return st
}

// errInterrupted is the sentinel that the hook from installInterrupt panics
// with. It never reaches a caller of this package. go-jsonnet recovers it
// internally and formats it into an error string. If the hook fired, guard's
// finish discards that string and returns ctx's own error instead.
var errInterrupted = interruptedError{}

type interruptedError struct{}

func (interruptedError) Error() string { return "liar: evaluation interrupted" }

// errNoInterrupt is the reason an evaluation with a deadline is refused when the
// hook could not be installed. Without the hook, the evaluation could not be
// stopped at that deadline.
var errNoInterrupt = &InternalError{Err: errors.New("go-jsonnet's EvalHook layout is not the one liar was built against, so an evaluation cannot be stopped at a timeout; run without one")}

// guard arms v's interrupt for one evaluation bounded by ctx. It returns finish,
// which the caller must call exactly once with the evaluation's error (nil on
// success). If ctx has no deadline or cancellation, Done() is nil and guard does
// nothing. This is the case for context.Background(), which RouteTable and every
// no-timeout caller pass. Those paths then pay no allocation, no AfterFunc and
// no atomic store, only the pre hook's own per-node cost.
//
// The error that finish returns is either err unchanged or, if the interrupt
// fired, ctx's own error (from context.Cause). The caller must treat that error
// as a timeout, never as Jsonnet's own output. Only a genuine Jsonnet failure
// gets the verbatim trace of *Error.
//
// If the hook is missing (hookLayoutOK failed), an evaluation runs unguarded
// unless ctx carries a deadline. A deadline is a timeout that the evaluation
// could not keep, so guard refuses it with errNoInterrupt before it starts. A ctx
// that can only be cancelled, such as a request's, runs on after a client
// leaves.
func (v *VM) guard(ctx context.Context) (finish func(err error) error, refused error) {
	unguarded := func(err error) error { return err }
	if v.interrupt == nil {
		if _, ok := ctx.Deadline(); ok {
			return nil, errNoInterrupt
		}
		return unguarded, nil
	}
	if ctx.Done() == nil {
		return unguarded, nil
	}
	run := &interruptRun{}
	v.interrupt.cur.Store(run)
	stopWatching := context.AfterFunc(ctx, func() { run.stop.Store(true) })
	// A read of an import is not a node, so the importer itself stops it. That
	// stop counts as the interrupt firing.
	v.imports.bind(ctx, func() { run.fired.Store(true) })
	return func(err error) error {
		stopWatching()
		v.imports.unbind()
		v.interrupt.cur.Store(nil)
		if run.fired.Load() {
			return context.Cause(ctx)
		}
		return err
	}, nil
}
