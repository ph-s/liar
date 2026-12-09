package loader

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/router"
)

// RouteTable loads vm's router into a route table. The warnings of the table
// include:
//   - each std.native name that the router's files call and liar has no native
//     for,
//   - each file that the router imports and that has a static error, which a
//     load does not read when only a route function reads it,
//   - a stale copy of the built-in libraries beside the router,
//   - a hidden field that is a near miss of one that liar reads,
//   - what the router's hidden `checks::` field reports, and
//   - how the hidden `onError::` field fails a sample of each error it shapes.
//
// A check that cannot run is also a warning, never a load error. The routes
// loaded, and a router that serves should keep serving while its author fixes
// the checks. A failing onError:: is a warning too: liar answers with its own
// body.
//
// timeout bounds the load, as it bounds a route. Zero means no bound. The route
// table, the checks and each onError:: sample each get the whole timeout.
func RouteTable(vm *eval.VM, timeout time.Duration) (*router.Table, error) {
	table, _, err := routeTable(vm, timeout)
	return table, err
}

// routeTable is like RouteTable, and also reports whether the router declares
// onError::.
func routeTable(vm *eval.VM, timeout time.Duration) (*router.Table, bool, error) {
	ctx, cancel := eval.WithTimeout(context.Background(), timeout)
	defer cancel()
	evaluated, err := vm.RouteTable(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, false, loadTimeoutError(timeout)
		}
		return nil, false, err
	}
	table, err := routerTable(evaluated)
	if err != nil {
		return nil, false, err
	}
	warnings := append(vm.UnknownNatives(), vm.ImportErrors()...)
	warnings = append(warnings, staleBuiltins(vm)...)
	warnings = append(warnings, hiddenTypos(vm, timeout)...)
	warnings = append(warnings, checks(vm, timeout)...)
	hasOnError, onErrorWarnings := onError(vm, timeout)
	return table.WithWarnings(append(warnings, onErrorWarnings...)), hasOnError, nil
}

// routerTable checks what each route evaluated to, which only the evaluation
// can show. It leaves the patterns to router.Load.
//
// The error it reports is for the first wrong route in field order, whichever
// check finds it. When a route has the wrong shape, the routes before it are
// loaded first. A pattern error or a tie among them is then reported instead.
func routerTable(evaluated []eval.RouteEntry) (*router.Table, error) {
	entries := make([]router.Entry, len(evaluated))
	for i, e := range evaluated {
		if err := shape(e); err != nil {
			if _, earlier := router.Load(entries[:i]); earlier != nil {
				return nil, earlier
			}
			return nil, err
		}
		entries[i] = router.Entry{Pattern: e.Pattern, Methods: e.Methods}
	}
	return router.Load(entries)
}

// shape returns an error if a route's value is not an object that maps methods
// to handlers. Otherwise it returns nil.
func shape(e eval.RouteEntry) error {
	switch {
	case e.Pattern == "store":
		// An author may try this spelling first. Without this case, the only
		// message says that it is not a path.
		return fmt.Errorf("route pattern %q must start with \"/\"; the initial store is a hidden field, written `store::`", e.Pattern)
	case e.Pattern == "checks":
		return fmt.Errorf("route pattern %q must start with \"/\"; the checks are a hidden field, written `checks::`", e.Pattern)
	case e.Pattern == eval.OnErrorField:
		return fmt.Errorf("route pattern %q must start with \"/\"; the function that shapes liar's own errors is a hidden field, written `onError::`", e.Pattern)
	case e.Type != "object":
		return fmt.Errorf("route %q: value must be an object mapping methods to handlers, got %s", e.Pattern, e.Type)
	}
	return nil
}

// loadTimeoutError returns the error for a load that --timeout stopped. It is
// not a Jsonnet error, and it says what happened in liar's own words. It
// unwraps to context.DeadlineExceeded, so that a command can tell a timeout
// from a router that does not load, as `liar routes` does with its exit code.
func loadTimeoutError(timeout time.Duration) error {
	return &loadTimeout{timeout: timeout}
}

type loadTimeout struct{ timeout time.Duration }

func (e *loadTimeout) Error() string {
	return fmt.Sprintf("the router did not finish loading within %s and was stopped; a loop at its top level never ends, and --timeout bounds loading as it bounds a route", e.timeout)
}

func (*loadTimeout) Unwrap() error { return context.DeadlineExceeded }

// checks runs the router's checks:: under its own context, not a caller's. A
// reload is shared by every request, so one client hanging up would cancel it
// for the rest. --timeout is what bounds loading. Threading a context through
// Load was rejected for that reason. contextcheck is silenced at the callers
// that reach this.
func checks(vm *eval.VM, timeout time.Duration) []string {
	ctx, cancel := eval.WithTimeout(context.Background(), timeout)
	defer cancel()
	problems, err := vm.Checks(ctx)
	var jsonnetErr *eval.Error
	switch {
	case err == nil:
		return problems
	case errors.Is(err, context.DeadlineExceeded):
		return []string{fmt.Sprintf("the router's checks:: did not finish within %s and were stopped, so nothing was checked", timeout)}
	case errors.As(err, &jsonnetErr):
		// Put the trace on lines of its own so that it reaches the reader
		// verbatim.
		return []string{"the router's checks:: raised an error, so nothing was checked:\n" + err.Error()}
	default:
		return []string{err.Error()}
	}
}

// FormatWarnings formats a route table's load-time warnings
// (router.Table.Warnings) as one line each. Every path that loads a router
// prints them this way: serve and mcp on every load, `liar routes` and
// `liar import` once. A warning worded one way on one path and another way on
// the next is worse than none. FormatWarnings returns one string, so that a
// server can write the block in one write, with no request's line inside it.
func FormatWarnings(warnings []string) string {
	var b strings.Builder
	for _, warning := range warnings {
		b.WriteString("liar: warning: " + warning + "\n")
	}
	return b.String()
}
