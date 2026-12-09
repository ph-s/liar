package loader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/router"
	"github.com/ph-s/liar/internal/watch"
)

// Options holds what a load for serving needs.
type Options struct {
	// Eval holds the options that each VM is built with: the router path, the
	// library path and ExtVars.
	Eval eval.Options
	// VMs is the pool size. Load builds at least one VM whatever this says.
	VMs int
	// Timeout bounds each step of the load that evaluates the router, as it
	// bounds a route. Zero means no bound.
	Timeout time.Duration
}

// Mock is what one load for serving produces. If the load failed, only Deps is
// set. Table is also set if the route table loaded before a later step failed.
type Mock struct {
	Table *router.Table
	Pool  *eval.Pool
	// Deps is what to watch to know when to load again. It is the router's
	// whole import tree. After a failure, it is as much of the tree as could be
	// found.
	Deps *watch.Set
	// Initial is the router's initial store, which is the data that the store
	// is seeded with. InitialErr is why it could not be evaluated. A route that
	// reads the store fails with that error. The error never fails the load.
	Initial    json.RawMessage
	InitialErr error
	// OnError reports whether the router declares the hidden onError:: that
	// shapes liar's own answers to a client's mistake. If it does not, those
	// answers are written without taking a VM.
	OnError bool
}

// NewVM calls eval.New for a router file. If the file is missing or unreadable,
// the error names it as the router file.
func NewVM(opts eval.Options) (*eval.VM, error) {
	vm, err := eval.New(opts)
	if err != nil {
		return nil, namedRouter(err)
	}
	return vm, nil
}

// namedRouter adds "router file" to an *eval.FileError, so that the error says
// what kind of file it is about. It returns any other error unchanged.
func namedRouter(err error) error {
	if fe := (*eval.FileError)(nil); errors.As(err, &fe) {
		return fmt.Errorf("liar file: %w", err)
	}
	return err
}

// Load loads opts' router for serving. A fresh VM probes the router file. Only
// after the probe succeeds does Load build and warm the rest of the pool
// (eval.NewWarmPool) and evaluate the initial store.
//
// The probe VM must be new every time Load runs. go-jsonnet's FileImporter
// caches file contents on first read and never re-stats them. A VM that had
// already seen a broken router file would keep reporting the same error after
// the user fixed it.
func Load(opts Options) (*Mock, error) {
	evalOpts := opts.Eval

	// failed records what to watch after a failed load. The load is then
	// retried when one of those paths changes, not on every request. The
	// router's directory stands in for the imports that the failed load could
	// not resolve. A missing import appears in that directory, which moves its
	// mtime.
	failed := func(m *Mock, paths []string) *Mock {
		m.Deps = watch.New(append(paths, filepath.Dir(evalOpts.RouterPath)))
		return m
	}

	probe, err := NewVM(evalOpts)
	if err != nil {
		return failed(&Mock{}, eval.RootsOf(evalOpts)), err
	}
	table, hasOnError, err := routeTable(probe, opts.Timeout)
	// Watch whatever imports can be found, whether or not the table loaded. A
	// router whose tree has a hole has what its files name, and a missing
	// import is covered by the directory it would appear in. A router that does
	// not parse has its roots only. Fixing a file triggers a reload that
	// recomputes the tree. The timeout bounds the walk's reads, as it bounds
	// each step of a load.
	ctx, cancel := eval.WithTimeout(context.Background(), opts.Timeout)
	deps := probe.ImportWatch(ctx)
	cancel()
	if err != nil {
		return failed(&Mock{}, deps), err
	}
	m := &Mock{Table: table, OnError: hasOnError}

	m.Pool, err = eval.NewWarmPool(evalOpts, probe, opts.VMs, opts.Timeout)
	err = namedRouter(err)
	if errors.Is(err, context.DeadlineExceeded) {
		err = loadTimeoutError(opts.Timeout)
	}
	if err != nil {
		m.Pool = nil
		return failed(m, deps), err
	}

	ctx, cancel = eval.WithTimeout(context.Background(), opts.Timeout)
	m.Initial, m.InitialErr = probe.InitialStore(ctx)
	cancel()
	if errors.Is(m.InitialErr, context.DeadlineExceeded) {
		m.InitialErr = fmt.Errorf("the router's store:: did not finish within %s and was stopped, so a route that reads the store fails", opts.Timeout)
	}
	m.Deps = watch.New(deps)
	return m, nil
}
