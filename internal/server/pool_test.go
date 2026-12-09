package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// TestPoolServesConcurrentRequests exercises the failure that a VM pool exists
// to prevent. go-jsonnet's importCache and FileImporter.fsCache are plain,
// unsynchronized maps. If two requests share one VM at the same time, that is a
// data race, not a slow path. Run the test with -race (just race). Without
// -race, it still checks correctness but proves nothing about safety.
func TestPoolServesConcurrentRequests(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{VMs: 4})

	const n = 50
	var wg sync.WaitGroup
	wg.Add(n)
	for range n {
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("GET", "/static", nil)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", w.Code)
			}
			if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"ok":true}`; got != want {
				t.Errorf("body = %s, want %s", got, want)
			}
		}()
	}
	wg.Wait()
}

// TestPoolSizeOneSerializes checks that 20 concurrent requests all get a 200
// from a pool of one VM. The benchmark can then compare this against larger
// pool sizes without a code change.
func TestPoolSizeOneSerializes(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{VMs: 1})

	const n = 20
	var wg sync.WaitGroup
	wg.Add(n)
	for range n {
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("GET", "/static", nil)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", w.Code)
			}
		}()
	}
	wg.Wait()
}

func TestPoolDefaultsToGOMAXPROCS(t *testing.T) {
	t.Parallel()
	s := New(Options{Eval: eval.Options{RouterPath: fixtureDir + "envelope.jsonnet"}})
	if err := s.LoadError(); err != nil {
		t.Fatalf("Server load: %v", err)
	}
	if got, want := poolSize(t, s.gen.Load().pool), s.opts.VMs; got != want {
		t.Fatalf("pool capacity = %d, want %d (opts.VMs after New() defaults it)", got, want)
	}
	if s.opts.VMs < 1 {
		t.Fatalf("opts.VMs = %d, want New() to have defaulted it to GOMAXPROCS", s.opts.VMs)
	}
}

// poolSize returns the number of VMs in p. It takes every VM and then puts them
// back. The count ends when the wait for one more VM times out, so p must be
// idle.
func poolSize(t *testing.T, p *eval.Pool) int {
	t.Helper()
	var taken []*eval.VM
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		vm, err := p.Get(ctx)
		cancel()
		if err != nil {
			break
		}
		taken = append(taken, vm)
	}
	for _, vm := range taken {
		p.Put(vm)
	}
	return len(taken)
}
