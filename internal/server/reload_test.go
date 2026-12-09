package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
	"github.com/ph-s/liar/internal/watch"
)

// writeFileAtomically replaces a file by writing a temporary file and renaming
// it, as a real editor saves. os.WriteFile truncates in place. A reload that
// reads the file during the write would see a torn, briefly empty file. In
// practice that gives a 500 that heals itself, but a test of the pool swap
// does not want to hit it.
//
// The rename is retried. On Windows, Go opens files for reading without
// FILE_SHARE_DELETE. A rename over a path that a concurrent reload is reading
// then fails with ERROR_ACCESS_DENIED. Those read handles live for
// microseconds, so a short retry clears the error, as it does in a real
// editor. On Unix the rename is atomic whatever handles are open, so the first
// attempt always wins.
//
// The opposite case is a reload where os.ReadFile reads the router during the
// rename and fails with ERROR_SHARING_VIOLATION. The retryingImporter in
// eval/importer.go retries on the read side.
func writeFileAtomically(t *testing.T, path, content string) {
	t.Helper()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", tmp, err)
	}
	var err error
	for range 50 {
		if err = os.Rename(tmp, path); err == nil {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("renaming %s: %v", tmp, err)
}

func getBody(t *testing.T, s *Server) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	return w.Code, strings.TrimSpace(w.Body.String())
}

// TestReloadPicksUpEditsAcrossTheImportTree checks that hot reload watches the
// whole dependency set. An edit to the router, to an imported library, or to
// an imported dataset shows up on the next request with no restart.
func TestReloadPicksUpEditsAcrossTheImportTree(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	lib := filepath.Join(dir, "lib.libsonnet")
	data := filepath.Join(dir, "data.json")

	testutil.WriteFile(t, data, `{"value":"one"}`)
	testutil.WriteFile(t, lib, `{ label: 'first' }`)
	testutil.WriteFile(t, router, `
local lib = import 'lib.libsonnet';
local data = import 'data.json';
{ '/x': { GET: { body: { label: lib.label, value: data.value } } } }
`)

	s := New(Options{
		Eval:   eval.Options{RouterPath: router},
		Reload: true,
		Log:    LogQuiet,
		ErrOut: &bytes.Buffer{},
	})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}

	if _, got := getBody(t, s); got != `{"label":"first","value":"one"}` {
		t.Fatalf("initial body = %s", got)
	}

	testutil.WriteFile(t, router, `
local lib = import 'lib.libsonnet';
local data = import 'data.json';
{ '/x': { GET: { body: { label: lib.label, value: data.value, v: 2 } } } }
`)
	testutil.Bump(t, router)
	if _, got := getBody(t, s); !strings.Contains(got, `"v":2`) {
		t.Fatalf("after editing the router, body = %s, want the new field", got)
	}

	testutil.WriteFile(t, lib, `{ label: 'second' }`)
	testutil.Bump(t, lib)
	if _, got := getBody(t, s); !strings.Contains(got, `"label":"second"`) {
		t.Fatalf("after editing the library, body = %s", got)
	}

	testutil.WriteFile(t, data, `{"value":"two"}`)
	testutil.Bump(t, data)
	if _, got := getBody(t, s); !strings.Contains(got, `"value":"two"`) {
		t.Fatalf("after editing the dataset, body = %s", got)
	}
}

// TestReloadWithABuiltinImport checks that a router that imports a library
// shipped in the binary still hot-reloads. The built-in library is not in the
// watch set. An edit to a real import beside it is.
func TestReloadWithABuiltinImport(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	lib := filepath.Join(dir, "lib.libsonnet")

	testutil.WriteFile(t, lib, `{ label: 'first' }`)
	testutil.WriteFile(t, router, `
local errors = import 'liar/errors.libsonnet';
local lib = import 'lib.libsonnet';
{ '/x': { GET(req): errors.notFound404(lib.label) } }
`)

	s := New(Options{
		Eval:   eval.Options{RouterPath: router},
		Reload: true,
		Log:    LogQuiet,
		ErrOut: &bytes.Buffer{},
	})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}

	code, got := getBody(t, s)
	if code != http.StatusNotFound || !strings.Contains(got, `"id":"first"`) {
		t.Fatalf("initial response = %d %s, want the built-in 404 envelope naming the label", code, got)
	}

	testutil.WriteFile(t, lib, `{ label: 'second' }`)
	testutil.Bump(t, lib)
	if _, got := getBody(t, s); !strings.Contains(got, `"id":"second"`) {
		t.Fatalf("after editing the library, body = %s", got)
	}
}

// TestReloadOffFreezesTheSnapshot pins the --no-reload escape hatch. The server
// never reloads. Every VM keeps its startup snapshot for the life of the
// process.
func TestReloadOffFreezesTheSnapshot(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `{ '/x': { GET: { body: { n: 1 } } } }`)

	s := New(Options{Eval: eval.Options{RouterPath: router}, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, got := getBody(t, s); got != `{"n":1}` {
		t.Fatalf("initial body = %s", got)
	}

	testutil.WriteFile(t, router, `{ '/x': { GET: { body: { n: 2 } } } }`)
	testutil.Bump(t, router)
	if _, got := getBody(t, s); got != `{"n":1}` {
		t.Fatalf("body after edit with Reload off = %s, want the stale {\"n\":1}", got)
	}
}

// TestReloadRecoversFromABrokenEdit checks that an edit that breaks the router
// gets the verbatim 500, as a router that fails to load does, but here the
// watcher finds the edit. Fixing the file recovers on the next request.
func TestReloadRecoversFromABrokenEdit(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	lib := filepath.Join(dir, "lib.libsonnet")
	testutil.WriteFile(t, lib, `{ v: 1 }`)
	testutil.WriteFile(t, router, `{ '/x': { GET: { body: (import 'lib.libsonnet') } } }`)

	s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if code, _ := getBody(t, s); code != http.StatusOK {
		t.Fatalf("initial status = %d", code)
	}

	// Break the library, not the router file. This shows that the watcher
	// rebuilds on a change to any member of the tree, and that an error in a
	// library comes through the reload.
	testutil.WriteFile(t, lib, `{ v: nope }`)
	testutil.Bump(t, lib)
	code, body := getBody(t, s)
	if code != http.StatusInternalServerError || !strings.Contains(body, "Unknown variable: nope") {
		t.Fatalf("after breaking the lib: status=%d body=%q, want a verbatim 500", code, body)
	}

	testutil.WriteFile(t, lib, `{ v: 3 }`)
	testutil.Bump(t, lib)
	if code, body := getBody(t, s); code != http.StatusOK || !strings.Contains(body, `"v":3`) {
		t.Fatalf("after fixing the lib: status=%d body=%q, want 200 with the new value", code, body)
	}
}

// TestReloadAJSONRouter checks that a liar.json is watched like any router.
// If an edit puts Jsonnet in it, the reload refuses the file, as the load
// does, until the file is plain JSON again.
func TestReloadAJSONRouter(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.json")
	testutil.WriteFile(t, router, `{"/x": {"GET": {"body": {"v": 1}}}}`)

	s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if code, body := getBody(t, s); code != http.StatusOK || body != `{"v":1}` {
		t.Fatalf("initial: status=%d body=%q", code, body)
	}

	steps := []struct {
		name     string
		content  string
		wantCode int
		want     string
	}{
		{"an edit", `{"/x": {"GET": {"body": {"v": 2}}}}`, http.StatusOK, `"v":2`},
		{"Jsonnet in it", `{"/x": {"GET": {"body": {v: 3}}}}`, http.StatusInternalServerError, "liar.json:1:26: not plain JSON"},
		{"plain JSON again", `{"/x": {"GET": {"body": {"v": 4}}}}`, http.StatusOK, `"v":4`},
	}
	for _, step := range steps {
		testutil.WriteFile(t, router, step.content)
		testutil.Bump(t, router)
		if code, body := getBody(t, s); code != step.wantCode || !strings.Contains(body, step.want) {
			t.Fatalf("after %s: status=%d body=%q, want %d with %q", step.name, code, body, step.wantCode, step.want)
		}
	}
}

// TestReloadUnderConcurrentLoad exercises the pool swap with requests in
// flight. Under -race, it checks that a reload does not hand a VM back to the
// wrong pool and does not race on the table pointer.
func TestReloadUnderConcurrentLoad(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	testutil.WriteFile(t, router, `{ '/x': { GET: function(req) { body: { ok: true } } } }`)

	s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, VMs: 4, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err != nil {
		t.Fatalf("load: %v", err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	// This is deferred so that a t.Fatalf below still stops and joins the
	// readers. t.Fatalf runs on this goroutine through runtime.Goexit. A reader
	// that calls t.Errorf after the test function returned panics the whole
	// binary.
	defer wg.Wait()
	defer close(stop)
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					w := httptest.NewRecorder()
					s.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
					if w.Code != http.StatusOK {
						t.Errorf("status = %d: %s", w.Code, w.Body.String())
						return
					}
				}
			}
		})
	}

	for i := 2; i < 12; i++ {
		writeFileAtomically(t, router, `{ '/x': { GET: function(req) { body: { ok: true, gen: `+strconv.Itoa(i)+` } } } }`)
		time.Sleep(5 * time.Millisecond)
	}
}

// TestDependencyStatThrottled checks the stat passes over the dependencies.
// Requests inside a WatchInterval share one pass, however many arrive at once.
// With no interval, each request makes its own pass. A router that failed to
// load follows the same rule.
func TestDependencyStatThrottled(t *testing.T) {
	const n = 10
	tests := []struct {
		name     string
		router   string
		interval time.Duration
		want     int64
	}{
		{"loaded, no interval", `{ '/a': { GET: { body: 1 } } }`, 0, n},
		{"loaded, inside the interval", `{ '/a': { GET: { body: 1 } } }`, time.Hour, 1},
		{"failed, no interval", `{ '/a': `, 0, n},
		{"failed, inside the interval", `{ '/a': `, time.Hour, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := filepath.Join(t.TempDir(), "liar.jsonnet")
			testutil.WriteFile(t, router, tt.router)
			s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, WatchInterval: tt.interval, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
			var passes atomic.Int64
			s.stat = func(deps *watch.Set) bool {
				passes.Add(1)
				return deps.Changed()
			}

			var wg sync.WaitGroup
			for range n {
				wg.Go(func() { s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/a", nil)) })
			}
			wg.Wait()
			if got := passes.Load(); got != tt.want {
				t.Errorf("%d requests made %d stat passes, want %d", n, got, tt.want)
			}
		})
	}
}
