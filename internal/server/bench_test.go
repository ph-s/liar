package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// This is the benchmark harness for this package. It has a generated
// 10,000-record JSON fixture and a single filter and paginate route.
//
// The dataset is generated into a temp directory and is not committed. It is
// about 1.5 MB of derived data, which would be most of the repository. A fixed
// generator with no RNG and no clock reproduces it byte for byte. That is the
// only way to make the numbers of two runs comparable. Only the router, which is
// the code under test, is checked in, at testdata/bench/liar.jsonnet.
//
// No cache sits in front of evaluation, and these numbers are the reason.
// go-jsonnet already keeps everything that does not depend on the request per
// VM, so a static route is computed once. The time of BenchmarkFilterPaginate
// is the route's own std.filter over its data. It is under the 25 ms that a
// request may take in a dev loop. A request cache would help only with
// byte-identical repeats of a dynamic route. It needs a key over the whole
// request, grows without bound, and must be invalidated on every reload.

const benchRecords = 10000

// benchDepartments holds the values of the categorical field that the filter
// benchmark selects on. The department of record i is benchDepartments[i%len],
// so one in every seven records matches "engineering".
var benchDepartments = []string{
	"engineering", "sales", "marketing", "support", "finance", "legal", "product",
}

// benchRecord is one row of the generated dataset. The field order here is the
// field order in the emitted JSON. That keeps the fixture byte-stable across
// runs and machines.
type benchRecord struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Email      string   `json:"email"`
	Department string   `json:"department"`
	Active     bool     `json:"active"`
	Score      int      `json:"score"`
	Tags       []string `json:"tags"`
}

// benchDataset returns the dataset as JSON. Every field is a pure function of
// the record index. It uses no math/rand and no time, because a fixture that
// differed between runs could not be compared against the numbers of an
// earlier run.
func benchDataset(n int) ([]byte, error) {
	recs := make([]benchRecord, n)
	for i := range recs {
		recs[i] = benchRecord{
			ID:         i,
			Name:       fmt.Sprintf("User %d", i),
			Email:      fmt.Sprintf("user%d@example.com", i),
			Department: benchDepartments[i%len(benchDepartments)],
			Active:     i%3 == 0,
			Score:      i % 100,
			Tags:       []string{fmt.Sprintf("tag-%d", i%10), fmt.Sprintf("tier-%d", i%3)},
		}
	}
	return json.Marshal(recs)
}

// benchDirPath is set by the benchDir once-func. TestMain removes the directory
// only if a benchmark created it. A plain `go test ./...` never calls
// benchDir, so it leaves nothing behind.
var benchDirPath string

// benchDir lays the harness out on disk once per test binary. It generates
// users.json and copies liar.jsonnet from testdata/bench/. The Jsonnet under
// test then stays reviewable in the repository, and it resolves
// `import 'users.json'` relative to itself.
var benchDir = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "liar-bench-")
	if err != nil {
		return "", err
	}

	data, err := benchDataset(benchRecords)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "users.json"), data, 0o644); err != nil {
		return "", err
	}

	for _, name := range []string{"liar.jsonnet", "stored.jsonnet"} {
		router, err := os.ReadFile(testutil.RootPath("testdata/bench") + "/" + name)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, name), router, 0o644); err != nil {
			return "", err
		}
	}

	benchDirPath = dir
	return dir, nil
})

func TestMain(m *testing.M) {
	// The testing package sets the exit code when TestMain returns.
	m.Run()
	if benchDirPath != "" {
		_ = os.RemoveAll(benchDirPath)
	}
}

// benchServer builds a server against the harness and warms every VM in the
// pool. Warming is required. Server.load forces only RouteTable, which walks
// std.objectFields and never touches the `import 'users.json'` thunk. Without
// warming, the first request on each VM would pay to parse the whole 1.5 MB
// file and distort the first iterations. The pool channel is FIFO, so
// sequential requests go round-robin through every VM.
func benchServer(b *testing.B, opts Options) *Server {
	b.Helper()
	return benchServerFor(b, "liar.jsonnet", opts)
}

// benchServerFor is benchServer for one of the routers of the harness.
func benchServerFor(b *testing.B, router string, opts Options) *Server {
	b.Helper()
	dir, err := benchDir()
	if err != nil {
		b.Fatalf("building the benchmark harness: %v", err)
	}

	opts.Eval.RouterPath = filepath.Join(dir, router)
	opts.Log = LogQuiet
	opts.ErrOut = io.Discard
	s := New(opts)
	if err := s.LoadError(); err != nil {
		b.Fatalf("Server load: %v", err)
	}

	for i := range 2 * s.opts.VMs {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "/users?department=engineering&limit=20", nil))
		if w.Code != http.StatusOK {
			b.Fatalf("warm-up request %d: status = %d, want 200: %s", i, w.Code, w.Body.String())
		}
	}
	return s
}

// benchRequest sends one GET and fails the benchmark if the status is not 200.
// A benchmark that silently returns 500 produces a misleadingly good number.
func benchRequest(b *testing.B, s *Server, target string) {
	b.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
	if w.Code != http.StatusOK {
		b.Fatalf("GET %s: status = %d, want 200: %s", target, w.Code, w.Body.String())
	}
}

// BenchmarkStaticRoute isolates the fixed per-request overhead of liar. The
// overhead is to build the eval snippet, marshal the request, parse the
// snippet, and decode and compact the envelope. There is no dataset and no
// filter.
func BenchmarkStaticRoute(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1})
	for b.Loop() {
		benchRequest(b, s, "/health")
	}
}

// BenchmarkStaticRouteWithReload is BenchmarkStaticRoute with hot reload on at
// its default cadence, which is a dependency scan on every request. The
// difference between the two is the cost of that scan. Here the scan is two
// os.Stat calls, for liar.jsonnet and users.json. The cost is measured
// against the fixed overhead of liar, about 0.14 ms. This number justifies
// reloading by default.
func BenchmarkStaticRouteWithReload(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1, Reload: true})
	for b.Loop() {
		benchRequest(b, s, "/health")
	}
}

// BenchmarkFilterPaginate is the headline number. It measures the latency of
// the edit loop that liar's performance goal names: "a route over a
// 10,000-record JSON file serves a filtered, paginated page fast enough not to
// be noticed". It runs at
// steady state on a single warm VM.
func BenchmarkFilterPaginate(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1})
	for b.Loop() {
		benchRequest(b, s, "/users?department=engineering&limit=20")
	}
}

// BenchmarkFilterPaginateWithTimeout is BenchmarkFilterPaginate with a timeout
// set to a production-like value. The difference between the two is the cost of
// the timeout machinery on the happy path. evaluate adds a goroutine, a timer,
// a channel and a CAS when a timeout is configured.
func BenchmarkFilterPaginateWithTimeout(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1, Timeout: 30 * time.Second})
	for b.Loop() {
		benchRequest(b, s, "/users?department=engineering&limit=20")
	}
}

// BenchmarkFilterPaginateParallel measures throughput across the whole pool.
func BenchmarkFilterPaginateParallel(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 0}) // GOMAXPROCS
	b.ResetTimer()                       // b.Loop resets the timer itself, but RunParallel does not, so drop the warm-up
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("GET", "/users?department=engineering&limit=20", nil))
			if w.Code != http.StatusOK {
				b.Errorf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
		}
	})
}

// BenchmarkFilterPaginateSerialized runs the same parallel load against a
// single VM. It gives the comparison with a pool size of one, with no code
// change.
func BenchmarkFilterPaginateSerialized(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1})
	b.ResetTimer() // b.Loop resets the timer itself, but RunParallel does not, so drop the warm-up
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("GET", "/users?department=engineering&limit=20", nil))
			if w.Code != http.StatusOK {
				b.Errorf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
		}
	})
}

// The next benchmarks measure the price of the tap. They are BenchmarkStaticRoute,
// BenchmarkFilterPaginate and its Parallel form, with Options.Tap on. `liar mcp`
// turns the tap on. The same three benchmarks with the tap off are the rows
// above. The names start with Tap, not end with WithTap, so that the
// StaticRoute* and FilterPaginate* rows stay the set with the tap off, which a
// baseline compares against.

func BenchmarkTapStaticRoute(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1, Tap: NewTap(TapSize)})
	for b.Loop() {
		benchRequest(b, s, "/health")
	}
}

func BenchmarkTapFilterPaginate(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1, Tap: NewTap(TapSize)})
	for b.Loop() {
		benchRequest(b, s, "/users?department=engineering&limit=20")
	}
}

// BenchmarkTapFilterPaginateParallel is the benchmark that could show
// contention, because eight VMs finish requests into one mutex.
func BenchmarkTapFilterPaginateParallel(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 0, Tap: NewTap(TapSize)}) // GOMAXPROCS
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("GET", "/users?department=engineering&limit=20", nil))
			if w.Code != http.StatusOK {
				b.Errorf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
		}
	})
}

// BenchmarkDetailByID forces a linear scan to the far end of the dataset.
func BenchmarkDetailByID(b *testing.B) {
	b.ReportAllocs()
	s := benchServer(b, Options{VMs: 1})
	target := fmt.Sprintf("/users/%d", benchRecords-1)
	for b.Loop() {
		benchRequest(b, s, target)
	}
}

// BenchmarkColdDataset measures the cost of the first request on a fresh VM.
// That cost is parsing and manifesting the whole 1.5 MB dataset, which the warm
// benchmarks above deliberately exclude. Each iteration uses a new Server, and
// the construction is not timed.
func BenchmarkColdDataset(b *testing.B) {
	b.ReportAllocs()
	dir, err := benchDir()
	if err != nil {
		b.Fatalf("building the benchmark harness: %v", err)
	}
	for b.Loop() {
		b.StopTimer()
		s := New(Options{
			Eval:   eval.Options{RouterPath: filepath.Join(dir, "liar.jsonnet")},
			VMs:    1,
			Log:    LogQuiet,
			ErrOut: io.Discard,
		})
		if err := s.LoadError(); err != nil {
			b.Fatalf("Server load: %v", err)
		}
		b.StartTimer()
		benchRequest(b, s, "/users?department=engineering&limit=20")
	}
}

// The next benchmarks measure the price of the written data, against the same
// library call over a static document. The stored collection cannot be indexed
// once per VM, as a static one can. So a list sorts its keys, and a write
// copies the collection that it touches. These numbers say how much that costs.

func BenchmarkStoredListFilterPaginate(b *testing.B) {
	b.ReportAllocs()
	s := benchServerFor(b, "stored.jsonnet", Options{VMs: 1})
	for b.Loop() {
		benchRequest(b, s, "/users?department=engineering&limit=20")
	}
}

func BenchmarkStaticDocumentListFilterPaginate(b *testing.B) {
	b.ReportAllocs()
	s := benchServerFor(b, "stored.jsonnet", Options{VMs: 1})
	for b.Loop() {
		benchRequest(b, s, "/static/users?department=engineering&limit=20")
	}
}

func BenchmarkStoredDetailByID(b *testing.B) {
	b.ReportAllocs()
	s := benchServerFor(b, "stored.jsonnet", Options{VMs: 1})
	target := fmt.Sprintf("/users/%d", benchRecords-1)
	for b.Loop() {
		benchRequest(b, s, target)
	}
}

func BenchmarkStaticDocumentDetailByID(b *testing.B) {
	b.ReportAllocs()
	s := benchServerFor(b, "stored.jsonnet", Options{VMs: 1})
	target := fmt.Sprintf("/static/users/%d", benchRecords-1)
	for b.Loop() {
		benchRequest(b, s, target)
	}
}

// BenchmarkStoredPatch is one write. It evaluates, validates and commits, and
// the commit copies the 10,000-entry collection.
func BenchmarkStoredPatch(b *testing.B) {
	b.ReportAllocs()
	s := benchServerFor(b, "stored.jsonnet", Options{VMs: 1})
	for b.Loop() {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("PATCH", "/users/5", strings.NewReader(`{"score":7}`))
		r.Header.Set("Content-Type", "application/json")
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			b.Fatalf("PATCH: status = %d, want 200: %s", w.Code, w.Body.String())
		}
	}
}

// BenchmarkStoredWriteParallel is the contended case, where every VM commits to
// the one collection.
func BenchmarkStoredWriteParallel(b *testing.B) {
	b.ReportAllocs()
	s := benchServerFor(b, "stored.jsonnet", Options{VMs: 0}) // GOMAXPROCS
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("PATCH", "/users/5", strings.NewReader(`{"score":7}`))
			r.Header.Set("Content-Type", "application/json")
			s.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				b.Errorf("PATCH: status = %d, want 200: %s", w.Code, w.Body.String())
			}
		}
	})
}
