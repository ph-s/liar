package eval

import (
	"context"
	"time"
)

// Pool hands out VMs to concurrent callers.
//
// go-jsonnet has no synchronization. jsonnet.VM.importCache and
// FileImporter.fsCache are plain maps, so two callers that share one VM cause
// a data race. Each VM is used by one caller at a time and is reused
// afterwards, which keeps its import cache warm.
//
// The channel holds the VMs and also limits concurrency. A caller that cannot
// receive a VM blocks until one is returned. Backpressure then needs no
// separate semaphore.
type Pool struct {
	vms chan *VM
}

// NewWarmPool returns a pool of n VMs built from opts. The pool holds first as
// one of them. first is a VM built from opts that has already read its router,
// and a load uses it to probe the router. NewWarmPool builds every other VM and
// makes it read the router before it returns.
//
// This is the purpose of the function. A VM fills its import cache on the
// first evaluation and never invalidates it. A VM built lazily could read the
// file after an edit that an earlier VM never saw. Building all VMs eagerly at
// the same moment keeps every VM's snapshot of the router identical.
//
// timeout bounds each VM's read. Zero means no bound. A read that the timeout
// stops returns the context's own error, as RouteTable does.
func NewWarmPool(opts Options, first *VM, n int, timeout time.Duration) (*Pool, error) {
	vms := make(chan *VM, max(n, 1))
	vms <- first
	for i := 1; i < n; i++ {
		vm, err := New(opts)
		if err != nil {
			return nil, err
		}
		ctx, cancel := WithTimeout(context.Background(), timeout)
		_, err = vm.RouteTable(ctx)
		cancel()
		if err != nil {
			return nil, err
		}
		vms <- vm
	}
	return &Pool{vms: vms}, nil
}

// Get takes a VM from the pool. It blocks until a VM is free or ctx is done.
// The caller must return the VM with Put exactly once.
func (p *Pool) Get(ctx context.Context) (*VM, error) {
	select {
	case vm := <-p.vms:
		return vm, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Put returns a VM to the pool.
func (p *Pool) Put(vm *VM) {
	p.vms <- vm
}
