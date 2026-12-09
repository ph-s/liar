package main

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// specServer serves files by path. It also answers a few paths as a hostile or broken server
// would: a login, a missing spec, a redirect and a body that does not end.
func specServer(t *testing.T, files map[string][]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/private.yaml":
			http.Error(w, "log in", http.StatusUnauthorized)
		case "/forbidden.yaml":
			http.Error(w, "no", http.StatusForbidden)
		case "/moved.yaml":
			http.Redirect(w, r, "/openapi.yaml", http.StatusFound)
		case "/huge.yaml":
			chunk := []byte(strings.Repeat("#", 1<<20) + "\n")
			for range specLimit>>20 + 2 {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		default:
			b, ok := files[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestImportFromURL checks liar import <url>. It must write the mock and a copy of the spec,
// and the header must name both. It must write nothing if the fetch or the spec fails.
func TestImportFromURL(t *testing.T) {
	t.Parallel()
	petstore := must(os.ReadFile(filepath.Join(specs, "petstore3", "openapi.yaml")))
	srv := specServer(t, map[string][]byte{
		"/openapi.yaml":    petstore,
		"/spec":            []byte(`{"openapi": "3.1.0", "info": {"title": "t", "version": "1"}, "paths": {"/a": {"get": {"responses": {"200": {"description": "ok"}}}}}}`),
		"/remote-ref.yaml": must(os.ReadFile(filepath.Join(specs, "errors", "remote-ref.yaml"))),
	})
	tests := []struct {
		name       string
		before     map[string]string
		arg        string
		wantCode   int
		wantStderr []string
		// Each file in wantFiles must exist afterwards and hold every string given for it.
		wantFiles  map[string][]string
		wantAbsent []string
	}{
		{
			name: "a URL writes the mock and keeps the spec in spec/",
			arg:  srv.URL + "/openapi.yaml",
			wantFiles: map[string][]string{
				"spec/openapi.yaml":  {string(petstore)},
				"liar.jsonnet":       {"liar import wrote these files from spec/openapi.yaml, once", "// spec/openapi.yaml was fetched from " + srv.URL + "/openapi.yaml.\n"},
				"routes/pet.jsonnet": nil,
			},
			wantAbsent: []string{"openapi.yaml"},
		},
		{
			name:      "a URL with no file name keeps the spec under the name of what it is written in",
			arg:       srv.URL + "/spec",
			wantFiles: map[string][]string{"spec/openapi.json": {`"openapi": "3.1.0"`}, "liar.jsonnet": {"from spec/openapi.json, once"}},
		},
		{
			name:      "a redirect is followed",
			arg:       srv.URL + "/moved.yaml",
			wantFiles: map[string][]string{"spec/moved.yaml": {string(petstore)}, "liar.jsonnet": {"fetched from " + srv.URL + "/moved.yaml."}},
		},
		{
			name:      "a spec of the user's own beside liar.jsonnet is left alone",
			before:    map[string]string{"openapi.yaml": "mine"},
			arg:       srv.URL + "/openapi.yaml",
			wantFiles: map[string][]string{"openapi.yaml": {"mine"}, "spec/openapi.yaml": {string(petstore)}},
		},
		{
			name:      "a password in the URL is not written into the mock",
			arg:       strings.Replace(srv.URL, "http://", "http://me:secret@", 1) + "/openapi.yaml",
			wantFiles: map[string][]string{"liar.jsonnet": {"fetched from http://me:xxxxx@"}},
		},
		{
			// The refusal names each file as the system writes its path: spec\openapi.yaml on Windows.
			name:       "a spec already in spec/ refuses everything",
			before:     map[string]string{"spec/openapi.yaml": "mine"},
			arg:        srv.URL + "/openapi.yaml",
			wantCode:   1,
			wantStderr: []string{"nothing was written", "  " + filepath.FromSlash("spec/openapi.yaml") + "\n", "run liar import again with --overwrite"},
			wantFiles:  map[string][]string{"spec/openapi.yaml": {"mine"}},
			wantAbsent: []string{"liar.jsonnet"},
		},
		{
			name:       "a missing spec names the status and writes nothing",
			arg:        srv.URL + "/gone.yaml",
			wantCode:   3,
			wantStderr: []string{"liar import: GET " + srv.URL + "/gone.yaml: 404 Not Found"},
			wantAbsent: []string{"liar.jsonnet", "spec/gone.yaml"},
		},
		{
			name:       "a login says liar sends no credentials",
			arg:        srv.URL + "/private.yaml",
			wantCode:   3,
			wantStderr: []string{"401 Unauthorized; liar sends no credentials: download the spec with yours and import the file"},
			wantAbsent: []string{"liar.jsonnet", "spec/private.yaml"},
		},
		{
			name:       "a refusal says the same",
			arg:        srv.URL + "/forbidden.yaml",
			wantCode:   3,
			wantStderr: []string{"403 Forbidden; liar sends no credentials"},
		},
		{
			name:       "a spec over the limit is not read to its end",
			arg:        srv.URL + "/huge.yaml",
			wantCode:   3,
			wantStderr: []string{"the spec is larger than 16 MiB"},
			wantAbsent: []string{"liar.jsonnet", "spec/huge.yaml"},
		},
		{
			name:       "a $ref to another URL is still refused, and nothing is written",
			arg:        srv.URL + "/remote-ref.yaml",
			wantCode:   3,
			wantStderr: []string{"points outside this file", "fetches nothing"},
			wantAbsent: []string{"liar.jsonnet", "spec/remote-ref.yaml"},
		},
		{
			name:       "a scheme liar does not fetch is a usage error",
			arg:        "ftp://example.com/openapi.yaml",
			wantCode:   2,
			wantStderr: []string{"liar import: reads a spec from a file or an http or https URL, not ftp://"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for p, content := range tt.before {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), content)
			}
			_, stderr, code := runIn(t, dir, "import", tt.arg)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\nstderr:\n%s", code, tt.wantCode, stderr)
			}
			for _, w := range tt.wantStderr {
				if !strings.Contains(stderr, w) {
					t.Errorf("stderr lacks %q:\n%s", w, stderr)
				}
			}
			for p, wants := range tt.wantFiles {
				b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
				if err != nil {
					t.Errorf("%s: %v", p, err)
					continue
				}
				for _, w := range wants {
					if !strings.Contains(string(b), w) {
						t.Errorf("%s lacks %q", p, w)
					}
				}
			}
			for _, p := range tt.wantAbsent {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err == nil {
					t.Errorf("%s exists, want it not written", p)
				}
			}
		})
	}
}

// TestImportFromURLThenCoverage checks that liar test --coverage uses the copy that an import
// from a URL kept. It reads the copy with the server gone. It reads the URL itself only if it
// gets the URL.
func TestImportFromURLThenCoverage(t *testing.T) {
	t.Parallel()
	pinned := must(os.ReadFile(filepath.Join(coverageFixture, "openapi.yaml")))
	moved := strings.Replace(string(pinned), "  /accounts/{id}:\n",
		"  /health:\n    get:\n      responses:\n        \"200\": { description: ok }\n  /accounts/{id}:\n", 1)
	srv := specServer(t, map[string][]byte{"/openapi.yaml": pinned, "/v2.yaml": []byte(moved)})

	dir := copyTree(t, coverageFixture)
	router := filepath.Join(dir, "liar.jsonnet")
	if _, stderr, code := runIn(t, dir, "test", "--coverage", "--spec", srv.URL+"/openapi.yaml", router); code != 0 {
		t.Fatalf("liar test --coverage against the URL of the spec the mock was made from: exit %d\n%s", code, stderr)
	}
	before := testutil.ReadTree(t, dir)
	stdout, stderr, code := runIn(t, dir, "test", "--coverage", "--spec", srv.URL+"/v2.yaml", router)
	if code != 3 {
		t.Fatalf("liar test --coverage against a newer spec: exit %d, want 3\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "GET /health") {
		t.Errorf("liar test --coverage against a newer spec does not name what it added:\n%s", stdout)
	}
	if after := testutil.ReadTree(t, dir); len(after) != len(before) {
		t.Errorf("liar test --coverage against a URL changed the folder: %d files before, %d after", len(before), len(after))
	}

	fresh := t.TempDir()
	if _, stderr, code := runIn(t, fresh, "import", srv.URL+"/openapi.yaml"); code != 0 {
		t.Fatalf("import: exit %d\n%s", code, stderr)
	}
	srv.Close()
	if stdout, stderr, code := runIn(t, fresh, "test", "--coverage", filepath.Join(fresh, "liar.jsonnet")); code == 1 || code == 2 || !strings.Contains(stdout, "coverage: ") {
		t.Fatalf("liar test --coverage with the server gone: exit %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

// TestImportOverwrite checks that --overwrite replaces what the import writes, for a file and
// for a URL. It must leave any other file in the folders it writes into, and name it.
func TestImportOverwrite(t *testing.T) {
	t.Parallel()
	path := must(filepath.Abs(filepath.Join(specs, "petstore3", "openapi.yaml")))
	srv := specServer(t, map[string][]byte{"/openapi.yaml": must(os.ReadFile(path))})
	for _, spec := range []string{path, srv.URL + "/openapi.yaml"} {
		t.Run(spec, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if _, stderr, code := runIn(t, dir, "import", spec); code != 0 {
				t.Fatalf("first import: exit %d\n%s", code, stderr)
			}
			edits := map[string]string{
				"model/Pet.libsonnet": "// edited by hand\n",
				"model/Old.libsonnet": "// what a previous version made\n",
				"README.md":           "mine\n",
			}
			if strings.HasPrefix(spec, "http") {
				edits["spec/openapi.yaml"] = "an older version\n"
			}
			for p, s := range edits {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), s)
			}
			_, stderr, code := runIn(t, dir, "import", spec)
			if code != 1 || !strings.Contains(stderr, "run liar import again with --overwrite") {
				t.Fatalf("import again: exit %d, want 1 naming --overwrite\n%s", code, stderr)
			}
			if b := must(os.ReadFile(filepath.Join(dir, "model", "Pet.libsonnet"))); string(b) != edits["model/Pet.libsonnet"] {
				t.Fatalf("a refused import changed model/Pet.libsonnet")
			}
			_, stderr, code = runIn(t, dir, "import", "--overwrite", spec)
			if code != 0 {
				t.Fatalf("import --overwrite: exit %d\n%s", code, stderr)
			}
			if !strings.Contains(stderr, "liar import: model/Old.libsonnet was not written by this import and is left as it was\n") {
				t.Errorf("stderr does not name the file left as it was:\n%s", stderr)
			}
			if strings.Contains(stderr, "README.md") {
				t.Errorf("stderr names a file outside the folders the import writes:\n%s", stderr)
			}
			for p, s := range edits {
				b := must(os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))))
				kept := p == "model/Old.libsonnet" || p == "README.md"
				if (string(b) == s) != kept {
					t.Errorf("%s: kept %v, want %v", p, string(b) == s, kept)
				}
			}
		})
	}
}

func TestImportOverwriteWithDryRunIsUsage(t *testing.T) {
	t.Parallel()
	_, stderr, code := runIn(t, t.TempDir(), "import", "--dry-run", "--overwrite", "spec.yaml")
	if code != 2 || !strings.Contains(stderr, "--dry-run writes nothing, so --overwrite has nothing to replace") {
		t.Fatalf("exit %d, want 2\n%s", code, stderr)
	}
}

// TestSpecClient checks the rules of the fetch that a proxy route and a send do not have. The
// client checks the certificate of the server, does not step down from https, and follows the
// proxy rule of the environment.
func TestSpecClient(t *testing.T) {
	t.Parallel()
	const spec = "openapi: 3.1.0\n"
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			http.Redirect(w, r, "http://127.0.0.1:1/openapi.yaml", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(spec))
	}))
	t.Cleanup(tlsSrv.Close)
	trusting := func(c *http.Client) *http.Client {
		pool := x509.NewCertPool()
		pool.AddCert(tlsSrv.Certificate())
		c.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		return c
	}
	direct := func(*http.Request) (*url.URL, error) { return nil, nil }

	if _, err := fetchSpec(newSpecClient(direct), tlsSrv.URL+"/openapi.yaml"); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a certificate no root signs: got %v, want a certificate error", err)
	}
	if b, err := fetchSpec(trusting(newSpecClient(direct)), tlsSrv.URL+"/openapi.yaml"); err != nil || string(b) != spec {
		t.Errorf("a trusted certificate: got %q, %v", b, err)
	}
	if _, err := fetchSpec(trusting(newSpecClient(direct)), tlsSrv.URL+"/down"); err == nil || !strings.Contains(err.Error(), "refused a redirect from https to http://127.0.0.1:1/openapi.yaml") {
		t.Errorf("a redirect from https to http: got %v", err)
	}

	// This proxy answers every request itself. A host that no resolver knows reaches it. A
	// loopback host does not reach it, under the rule of the environment.
	var mu sync.Mutex
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Host)
		mu.Unlock()
		_, _ = w.Write([]byte(spec))
	}))
	t.Cleanup(proxy.Close)
	viaProxy := func(r *http.Request) (*url.URL, error) {
		if r.URL.Hostname() == "127.0.0.1" {
			return nil, nil
		}
		return url.Parse(proxy.URL)
	}
	if b, err := fetchSpec(newSpecClient(viaProxy), "http://spec.example.invalid/openapi.yaml"); err != nil || string(b) != spec {
		t.Fatalf("through the proxy: got %q, %v", b, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || asked[0] != "spec.example.invalid" {
		t.Errorf("the proxy was asked for %q, want [spec.example.invalid]", asked)
	}
}

func TestSavedName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url, body, want string
	}{
		{"https://api.example.com/openapi.yaml", "openapi: 3.1.0", "openapi.yaml"},
		{"https://api.example.com/v3/petstore.YML?raw=1", "openapi: 3.1.0", "petstore.YML"},
		{"https://api.example.com/spec.json", "{}", "spec.json"},
		{"https://api.example.com/v3/api-docs", "  {\"openapi\": \"3.1.0\"}", "openapi.json"},
		{"https://api.example.com/v3/api-docs", "openapi: 3.1.0", "openapi.yaml"},
		{"https://api.example.com/", "openapi: 3.1.0", "openapi.yaml"},
		{"https://api.example.com/.yaml", "openapi: 3.1.0", "openapi.yaml"},
		{"https://api.example.com/v1.2_pets-api.yaml", "openapi: 3.1.0", "v1.2_pets-api.yaml"},
		// A decoded \ is a separator on Windows, and .. would climb out of the mock's folder.
		{"https://h/x/a%5C..%5C..%5Cevil.yaml", "openapi: 3.1.0", "openapi.yaml"},
		// A line break would end the comment in liar.jsonnet that names the file.
		{"https://h/x/spec%0Aassert%20false%20%23.json", "{}", "openapi.json"},
		{"https://h/x/my%20spec.yaml", "openapi: 3.1.0", "openapi.yaml"},
		{"https://h/x/sp%C3%A9c.yaml", "openapi: 3.1.0", "openapi.yaml"},
	}
	for _, tt := range tests {
		if got := savedName(tt.url, []byte(tt.body)); got != tt.want {
			t.Errorf("savedName(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}

func TestOtherScheme(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"ftp://example.com/a.yaml": "ftp",
		"file:///tmp/a.yaml":       "file",
		"HTTPS://example.com/a":    "",
		"http://example.com/a":     "",
		"openapi.yaml":             "",
		`C:\specs\openapi.yaml`:    "",
		"a b://c":                  "",
	}
	for arg, want := range tests {
		if got := otherScheme(arg); got != want {
			t.Errorf("otherScheme(%q) = %q, want %q", arg, got, want)
		}
	}
}
