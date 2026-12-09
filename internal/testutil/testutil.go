// Package testutil holds what the tests of more than one package need. Only
// _test.go files import it. Nothing here belongs in the binary.
package testutil

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io/fs"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Root resolves rel, a slash-separated path, against the repository root. It
// finds the root by walking up from the working directory of the test (the
// folder of the package) to go.mod. A test can then name
// testdata/routers/x.jsonnet instead of counting how many folders it sits below
// the root.
func Root(tb testing.TB, rel string) string {
	tb.Helper()
	p, err := rootPath(rel)
	if err != nil {
		tb.Fatal(err)
	}
	return p
}

// RootPath is Root for a package-level variable, where there is no t. A test
// binary that is re-run as a command from another folder (testscript does)
// still initialises its variables. If there is no go.mod above the working
// directory, RootPath returns a path that cannot exist instead of panicking.
// The tests that read it are not running there.
func RootPath(rel string) string {
	p, err := rootPath(rel)
	if err != nil {
		return filepath.Join(os.TempDir(), "no-go.mod-above-the-working-directory", filepath.FromSlash(rel))
	}
	return p
}

func rootPath(rel string) (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, filepath.FromSlash(rel)), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("testutil: no go.mod above the working directory")
		}
		dir = parent
	}
}

// WriteFile writes content to path, making the folders above it.
func WriteFile(tb testing.TB, path, content string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		tb.Fatalf("writing %s: %v", path, err)
	}
}

// CanonicalJSON decodes raw and encodes it again, so two JSON values compare
// the same regardless of field order. encoding/json sorts map keys.
func CanonicalJSON(tb testing.TB, raw []byte) string {
	tb.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		tb.Fatalf("invalid JSON %s: %v", raw, err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		tb.Fatalf("re-marshaling: %v", err)
	}
	return string(out)
}

// SameJSON reports whether a and b are the same JSON value. It compares text
// that is not JSON as text. A caller that holds two outputs of either kind
// then gets one answer.
func SameJSON(tb testing.TB, a, b string) bool {
	tb.Helper()
	var va, vb any
	if json.Unmarshal([]byte(a), &va) != nil || json.Unmarshal([]byte(b), &vb) != nil {
		return a == b
	}
	ja, _ := json.Marshal(va)
	jb, _ := json.Marshal(vb)
	return bytes.Equal(ja, jb)
}

// ReadTree returns every file under dir. The keys are slash-separated paths
// relative to dir.
func ReadTree(tb testing.TB, dir string) map[string][]byte {
	tb.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}
	return out
}

// AssertTree fails the test unless dir holds exactly the files in want. The
// keys of want are slash-separated paths.
func AssertTree(tb testing.TB, dir string, want map[string]string) {
	tb.Helper()
	got := ReadTree(tb, dir)
	for _, p := range slices.Sorted(maps.Keys(want)) {
		if g, ok := got[p]; !ok {
			tb.Errorf("%s is missing", p)
		} else if string(g) != want[p] {
			tb.Errorf("%s holds %d bytes not the ones expected (%.40q...)", p, len(g), g)
		}
	}
	var extra []string
	for p := range got {
		if _, ok := want[p]; !ok {
			extra = append(extra, p)
		}
	}
	slices.Sort(extra)
	if len(extra) > 0 {
		tb.Errorf("unexpected files: %s", strings.Join(extra, ", "))
	}
}

// Bump advances the mtime of a file. A Changed() check then fires even if an
// edit lands within the mtime resolution of the filesystem and keeps the same
// size.
func Bump(tb testing.TB, path string) {
	tb.Helper()
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, future, future); err != nil {
		tb.Fatalf("chtimes %s: %v", path, err)
	}
}

// WaitFor polls cond until it holds. If cond does not hold within timeout,
// WaitFor fails the test with what(). The what argument is a function so that
// it reads the state as it is at that moment, such as a log, and not as it was
// when the wait began. Use WaitFor for a condition that another goroutine or
// process makes true. If the code under test exposes an event, wait on that
// instead.
func WaitFor(tb testing.TB, cond func() bool, timeout time.Duration, what func() string) {
	tb.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			tb.Fatalf("not within %s: %s", timeout, what())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// WriteCA writes a certificate and key as PEM into dir. If isCA is set, the
// certificate is an authority valid until notAfter, like the one that
// mkcert -CAROOT holds. If isCA is not set, it is a plain server certificate.
func WriteCA(tb testing.TB, dir string, notAfter time.Time, isCA bool) (certFile, keyFile string, ca *x509.Certificate) {
	tb.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test authority"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	if isCA {
		template.IsCA = true
		template.KeyUsage |= x509.KeyUsageCertSign
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		tb.Fatal(err)
	}
	ca, err = x509.ParseCertificate(der)
	if err != nil {
		tb.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		tb.Fatal(err)
	}
	certFile = filepath.Join(dir, "ca.pem")
	keyFile = filepath.Join(dir, "ca-key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		tb.Fatal(err)
	}
	return certFile, keyFile, ca
}
