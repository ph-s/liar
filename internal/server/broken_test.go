package server

import (
	"bytes"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// TestBrokenRouterServesAndRecovers checks the default behaviour. A router
// that fails to load does not stop the server. While the router stays broken,
// every request gets a 500 with the verbatim Jsonnet error. After the file is
// fixed on disk, the next request succeeds with no restart.
//
// The recovery is the part that can regress without notice. The go-jsonnet
// FileImporter caches file contents on first read and never re-stats them
// (verified against v0.22.0). A VM that already read the broken file would
// report the same error forever. Recovery works only because Server.load()
// builds a new VM on every retry while the router is broken.
func TestBrokenRouterServesAndRecovers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	routerPath := filepath.Join(dir, "liar.jsonnet")

	broken := "{\n  '/broken': { GET: { body: undefined_variable } },\n}\n"
	if err := os.WriteFile(routerPath, []byte(broken), 0o644); err != nil {
		t.Fatalf("writing broken router: %v", err)
	}

	s := New(Options{Eval: eval.Options{RouterPath: routerPath}})
	if err := s.LoadError(); err == nil {
		t.Fatal("New() with a broken router: LoadError() = nil, want an error")
	} else if !strings.Contains(err.Error(), "Unknown variable: undefined_variable") {
		t.Fatalf("LoadError() = %v, want it to name the Jsonnet error", err)
	}

	for i := range 2 {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "/broken", nil))
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("attempt %d: status = %d, want 500", i, w.Code)
		}
		if !strings.Contains(w.Body.String(), "Unknown variable: undefined_variable") {
			t.Fatalf("attempt %d: body = %q, want the verbatim Jsonnet error", i, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "liar.jsonnet:2") {
			t.Fatalf("attempt %d: body = %q, want file:line intact", i, w.Body.String())
		}
	}

	fixed := "{\n  '/broken': { GET: { body: { fixed: true } } },\n}\n"
	if err := os.WriteFile(routerPath, []byte(fixed), 0o644); err != nil {
		t.Fatalf("writing fixed router: %v", err)
	}

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/broken", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("after fixing the file: status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"fixed":true}`; got != want {
		t.Fatalf("after fixing the file: body = %s, want %s", got, want)
	}
	if err := s.LoadError(); err != nil {
		t.Fatalf("LoadError() after recovery = %v, want nil", err)
	}

	// With Reload off (the zero value, as in New(Options{}) here), a router
	// that loaded successfully is frozen. An edit has no effect until the
	// process restarts. reload_test.go covers hot reload (Reload: true).
	edited := "{\n  '/broken': { GET: { body: { fixed: false } } },\n}\n"
	if err := os.WriteFile(routerPath, []byte(edited), 0o644); err != nil {
		t.Fatalf("writing edited router: %v", err)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/broken", nil))
	if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"fixed":true}`; got != want {
		t.Fatalf("body after editing an already-loaded router with Reload off = %s, want the stale cached value %s", got, want)
	}
}

// TestExtCodeFileMissingIsAPerRequest500 pins a consequence of the file flags
// becoming an `import`. --var-file is lazy, so a path that does not exist is
// not a load failure. The server starts cleanly and LoadError stays nil, so
// a check of LoadError at startup has nothing to act on. Every request gets a
// 500 with the verbatim import error.
// The alternative is to force every ext var at load. That would break the
// laziness of RouteTable, so this behaviour is deliberate, not a gap.
func TestExtCodeFileMissingIsAPerRequest500(t *testing.T) {
	t.Parallel()
	opts := Options{Eval: eval.Options{
		RouterPath: fixtureDir + "extcode.jsonnet",
		ExtCodes:   map[string]string{"config": "import @'/no/such/config.jsonnet'"},
	}}
	s := New(opts)
	if err := s.LoadError(); err != nil {
		t.Fatalf("LoadError() = %v, want nil: a missing --var-file path is not a load failure", err)
	}

	for i := range 2 {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "/config", nil))
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("attempt %d: status = %d, want 500", i, w.Code)
		}
		if body := w.Body.String(); !strings.Contains(body, "config.jsonnet") ||
			!strings.Contains(body, "<extvar:config>") {
			t.Fatalf("attempt %d: body = %q, want the verbatim import error naming the path and the extvar frame", i, body)
		}
	}
}

// TestFailFastReportsTheLoadError checks that LoadError is set even though New
// never returns an error. The CLI layer (--strict) decides whether the error is
// fatal. The Server does not.
func TestFailFastReportsTheLoadError(t *testing.T) {
	t.Parallel()
	s := New(Options{Eval: eval.Options{RouterPath: fixtureDir + "malformed.jsonnet"}})
	err := s.LoadError()
	if err == nil {
		t.Fatal("LoadError() = nil, want the malformed router's error")
	}
	// ToSlash keeps the assertion true on Windows. There the router path is
	// resolved with backslashes, and go-jsonnet echoes it back that way.
	if !strings.Contains(filepath.ToSlash(err.Error()), "testdata/routers/malformed.jsonnet:3:29-47 Unknown variable: undefined_variable") {
		t.Fatalf("LoadError() = %v, want file:line intact", err)
	}
}

// TestBrokenRouterIsRetriedOnlyWhenSomethingChanges checks that a router that
// does not load is loaded again when a file it depends on changes, and not
// before. N requests print the trace once and share one failed load. They do
// not each take the write lock to load the same bytes and print the same trace
// again.
//
// The test tells one load from another by the error it kept. A new load makes
// a new *eval.Error.
func TestBrokenRouterIsRetriedOnlyWhenSomethingChanges(t *testing.T) {
	tests := []struct {
		name string
		// files is written before the server starts. liar.jsonnet is the file
		// that is served.
		files map[string]string
		// fix is written to fixFile, and then the mtime of fixFile is bumped.
		// This happens between the broken requests and the one that must
		// recover.
		fixFile, fix string
	}{
		{
			name:    "the router itself",
			files:   map[string]string{"liar.jsonnet": "{ '/x': { GET: { body: undefined_variable } } }"},
			fixFile: "liar.jsonnet",
			fix:     "{ '/x': { GET: { body: { ok: true } } } }",
		},
		{
			name: "an import that fails at run time",
			files: map[string]string{
				"liar.jsonnet":  "local lib = import 'lib.libsonnet'; { '/x': { GET: { body: lib } }, '/other': lib.nope }",
				"lib.libsonnet": "{ v: 1 }",
			},
			fixFile: "lib.libsonnet",
			fix:     "{ nope: { GET: { body: { ok: true } } } }",
		},
		{
			name:    "an import that does not exist yet",
			files:   map[string]string{"liar.jsonnet": "{ '/x': import 'lib.libsonnet' }"},
			fixFile: "lib.libsonnet",
			fix:     "{ GET: { body: { ok: true } } }",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tt.files {
				testutil.WriteFile(t, filepath.Join(dir, name), content)
			}
			var errOut bytes.Buffer
			s := New(Options{
				Eval:   eval.Options{RouterPath: filepath.Join(dir, "liar.jsonnet")},
				Log:    LogQuiet,
				ErrOut: &errOut,
			})
			first := s.LoadError()
			if first == nil {
				t.Fatal("LoadError() = nil, want the broken router's error")
			}
			trace := strings.TrimSpace(first.Error())

			for i := range 5 {
				code, body := getBody(t, s)
				if code != http.StatusInternalServerError || body != trace {
					t.Fatalf("request %d: %d %q, want the 500 with the load error verbatim", i, code, body)
				}
			}
			if s.LoadError() != first { //nolint:errorlint // a reload builds a new error, so identity is the only way to see that no reload ran
				t.Fatal("the router was loaded again with nothing it depends on changed")
			}
			if got := strings.Count(errOut.String(), trace); got != 1 {
				t.Fatalf("the trace was printed %d times, want once:\n%s", got, errOut.String())
			}

			testutil.WriteFile(t, filepath.Join(dir, tt.fixFile), tt.fix)
			testutil.Bump(t, filepath.Join(dir, tt.fixFile))
			testutil.Bump(t, dir) // a file created within the same mtime tick can leave the directory's mtime unchanged
			if code, body := getBody(t, s); code != http.StatusOK || !strings.Contains(body, "ok") {
				t.Fatalf("after the fix: %d %q, want 200", code, body)
			}
			if err := s.LoadError(); err != nil {
				t.Fatalf("LoadError() after the fix = %v", err)
			}
		})
	}

	t.Run("a second break is a second trace", func(t *testing.T) {
		dir := t.TempDir()
		router := filepath.Join(dir, "liar.jsonnet")
		testutil.WriteFile(t, router, "{ '/x': { GET: { body: undefined_variable } } }")
		var errOut bytes.Buffer
		s := New(Options{Eval: eval.Options{RouterPath: router}, Log: LogQuiet, ErrOut: &errOut})
		getBody(t, s)

		testutil.WriteFile(t, router, "{ '/x': { GET: { body: other_undefined } } }")
		testutil.Bump(t, router)
		for range 3 {
			if _, body := getBody(t, s); !strings.Contains(body, "other_undefined") {
				t.Fatalf("body = %q, want the new error", body)
			}
		}
		if got := strings.Count(errOut.String(), "other_undefined"); got != 1 {
			t.Fatalf("the new trace was printed %d times, want once:\n%s", got, errOut.String())
		}
	})
}

// TestLoadIsBoundedByTimeout checks two cases. A router whose top level cannot
// finish loading fails the load at --timeout, as a route that cannot finish
// fails its request. A router whose store:: cannot finish still serves the
// routes that do not read the store.
func TestLoadIsBoundedByTimeout(t *testing.T) {
	t.Run("the route table", func(t *testing.T) {
		start := time.Now()
		s := New(Options{
			Eval:    eval.Options{RouterPath: testutil.Root(t, "testdata/routers/load-forever.jsonnet")},
			Timeout: 100 * time.Millisecond,
			Log:     LogQuiet,
			ErrOut:  io.Discard,
		})
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("New took %s with a 100ms timeout", elapsed)
		}
		err := s.LoadError()
		if err == nil || !strings.Contains(err.Error(), "did not finish loading within 100ms") {
			t.Fatalf("LoadError() = %v, want the load to be stopped at the timeout", err)
		}
	})

	t.Run("the initial store", func(t *testing.T) {
		start := time.Now()
		s := New(Options{
			Eval:    eval.Options{RouterPath: testutil.Root(t, "testdata/routers/store-forever.jsonnet")},
			Timeout: 100 * time.Millisecond,
			Log:     LogQuiet,
			ErrOut:  io.Discard,
		})
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("New took %s with a 100ms timeout", elapsed)
		}
		if err := s.LoadError(); err != nil {
			t.Fatalf("LoadError() = %v: a store:: that cannot finish is not a load failure", err)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "/fast", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("/fast = %d %s, want 200: a route that never reads the store still serves", w.Code, w.Body)
		}
		if got := s.store.Current().Err(); got == nil || !strings.Contains(got.Error(), "store:: did not finish within 100ms") {
			t.Fatalf("the store's error = %v, want it to name the timeout", got)
		}
	})
}

// TestBrokenRouterSeesAnImportCreatedInASubdirectory checks a router that fails
// because an import in a subdirectory is missing. Once the file is created,
// the router loads on the next request, though nothing in the router's own
// directory changed. The test bumps only the directory where the file appears.
// A watch of the router's directory alone would not see that change.
func TestBrokenRouterSeesAnImportCreatedInASubdirectory(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// files is written before the server starts. dirs are created empty.
		files map[string]string
		dirs  []string
		// create is written once the router has failed. changed is the only
		// directory whose mtime is bumped.
		create  map[string]string
		changed string
	}{
		{
			name:    "the file, in a directory that exists",
			files:   map[string]string{"liar.jsonnet": "{ '/x': import 'lib/x.libsonnet' }"},
			dirs:    []string{"lib"},
			create:  map[string]string{"lib/x.libsonnet": "{ GET: { body: { ok: true } } }"},
			changed: "lib",
		},
		{
			name:    "the file and its directory",
			files:   map[string]string{"liar.jsonnet": "{ '/x': import 'lib/x.libsonnet' }"},
			create:  map[string]string{"lib/x.libsonnet": "{ GET: { body: { ok: true } } }"},
			changed: ".",
		},
		{
			name:    "a directory two levels down",
			files:   map[string]string{"liar.jsonnet": "{ '/x': import 'lib/sub/x.libsonnet' }"},
			dirs:    []string{"lib"},
			create:  map[string]string{"lib/sub/x.libsonnet": "{ GET: { body: { ok: true } } }"},
			changed: "lib",
		},
		{
			name: "imported by an import, beside it",
			files: map[string]string{
				"liar.jsonnet":    "{ '/x': import 'lib/a.libsonnet' }",
				"lib/a.libsonnet": "import 'b.libsonnet'",
			},
			create:  map[string]string{"lib/b.libsonnet": "{ GET: { body: { ok: true } } }"},
			changed: "lib",
		},
		{
			name: "read with importstr",
			// The text is the route's method key, so the load reads the file.
			files:   map[string]string{"liar.jsonnet": "{ '/x': { [importstr 'text/greeting.txt']: { body: { ok: true } } } }"},
			dirs:    []string{"text"},
			create:  map[string]string{"text/greeting.txt": "GET"},
			changed: "text",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for _, d := range tt.dirs {
				if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for name, content := range tt.files {
				testutil.WriteFile(t, filepath.Join(dir, name), content)
			}
			s := New(Options{Eval: eval.Options{RouterPath: filepath.Join(dir, "liar.jsonnet")}, Log: LogQuiet, ErrOut: io.Discard})
			if s.LoadError() == nil {
				t.Fatal("the router loaded with its import missing")
			}
			if code, _ := getBody(t, s); code != http.StatusInternalServerError {
				t.Fatalf("before the fix: %d, want the 500", code)
			}

			for name, content := range tt.create {
				testutil.WriteFile(t, filepath.Join(dir, name), content)
			}
			testutil.Bump(t, filepath.Join(dir, tt.changed))
			if code, body := getBody(t, s); code != http.StatusOK || !strings.Contains(body, "ok") {
				t.Fatalf("after creating %v: %d %q, want 200", slices.Collect(maps.Keys(tt.create)), code, body)
			}
		})
	}
}
