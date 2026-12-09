package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
	"github.com/ph-s/liar/internal/tlscert"
)

// writeCertPair writes a fresh certificate and key as PEM into dir, in the shape
// mkcert leaves behind. It returns their paths and the certificate. The test
// generates the pair instead of keeping it in testdata/, where it would expire.
func writeCertPair(t *testing.T, dir string) (certFile, keyFile string, leaf *x509.Certificate) {
	t.Helper()
	cert, err := tlscert.SelfSigned(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile, cert.Leaf
}

// TestServeTLSFlags checks that --tls-cert and --tls-key are one setting given
// in two halves, as are --tls-ca and --tls-ca-key, and that --tls needs
// neither. Only one of the three chooses the certificate.
func TestServeTLSFlags(t *testing.T) {
	t.Parallel()
	const halves = "liar serve: --tls-cert and --tls-key go together"
	const caHalves = "liar serve: --tls-ca and --tls-ca-key go together"
	const one = "liar serve: --tls, --tls-cert and --tls-ca each choose the certificate; pass one"
	tests := []struct {
		name    string
		args    []string
		wantMsg string // "" for flags that go together
	}{
		{"cleartext by default", nil, ""},
		{"--tls alone", []string{"--tls"}, ""},
		{"both halves", []string{"--tls-cert", "c.pem", "--tls-key", "k.pem"}, ""},
		{"--tls-cert alone", []string{"--tls-cert", "c.pem"}, halves},
		{"--tls-key alone", []string{"--tls-key", "k.pem"}, halves},
		{"--tls with one half", []string{"--tls", "--tls-key", "k.pem"}, halves},
		{"both CA halves", []string{"--tls-ca", "ca.pem", "--tls-ca-key", "ca-key.pem"}, ""},
		{"--tls-ca alone", []string{"--tls-ca", "ca.pem"}, caHalves},
		{"--tls-ca-key alone", []string{"--tls-ca-key", "ca-key.pem"}, caHalves},
		{"--tls and --tls-ca", []string{"--tls", "--tls-ca", "ca.pem", "--tls-ca-key", "ca-key.pem"}, one},
		{"--tls-cert and --tls-ca", []string{"--tls-cert", "c.pem", "--tls-key", "k.pem", "--tls-ca", "ca.pem", "--tls-ca-key", "ca-key.pem"}, one},
		{"--tls and --tls-cert", []string{"--tls", "--tls-cert", "c.pem", "--tls-key", "k.pem"}, one},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sf, err := parseServe(t, tt.args)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			serve, _, err := newRootCmd(testEnv(io.Discard, io.Discard, "", nil)).Find([]string{"serve"})
			if err != nil {
				t.Fatal(err)
			}
			err = sf.check(serve)
			if tt.wantMsg == "" {
				if err != nil {
					t.Fatalf("check() = %v, want nil", err)
				}
				return
			}
			var stderr strings.Builder
			if code := report(err, &stderr); code != 2 || !strings.HasPrefix(stderr.String(), tt.wantMsg) {
				t.Errorf("exit %d, stderr %q; want exit 2 and %q", code, stderr.String(), tt.wantMsg)
			}
		})
	}
}

// TestRunServeTLS checks that serve answers https under --tls and under a
// certificate it is given, says so in the line it prints, and keeps to HTTP/1.1.
func TestRunServeTLS(t *testing.T) {
	certFile, keyFile, leaf := writeCertPair(t, t.TempDir())
	trusting := x509.NewCertPool()
	trusting.AddCert(leaf)
	caFile, caKeyFile, ca := testutil.WriteCA(t, t.TempDir(), time.Now().Add(24*time.Hour), true)
	trustingCA := x509.NewCertPool()
	trustingCA.AddCert(ca)

	tests := []struct {
		name   string
		flags  []string
		client *tls.Config
	}{
		{"--tls", []string{"--tls"}, &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // --tls makes a throwaway certificate nothing could trust
		{"--tls-cert and --tls-key", []string{"--tls-cert", certFile, "--tls-key", keyFile}, &tls.Config{RootCAs: trusting}},
		// The client connects by IP address, so it sends no server name and the
		// certificate names the address it connected to.
		{"--tls-ca and --tls-ca-key", []string{"--tls-ca", caFile, "--tls-ca-key", caKeyFile}, &tls.Config{RootCAs: trustingCA}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stderr, _ := start(t, append([]string{"serve", testutil.Root(t, "examples/minimal/liar.jsonnet"), "--port", "0", "-q"}, tt.flags...)...)
			addr := boundAddr(t, stderr)
			if want := "listening on https://" + addr; !strings.Contains(stderr.String(), want) {
				t.Fatalf("stderr = %q, want %q", stderr.String(), want)
			}

			client := &http.Client{Transport: &http.Transport{TLSClientConfig: tt.client, ForceAttemptHTTP2: true}}
			resp, err := client.Get("https://" + addr + "/health")
			if err != nil {
				t.Fatalf("GET https://%s/health: %v", addr, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status = %d, want 200", resp.StatusCode)
			}
			if resp.ProtoMajor != 1 {
				t.Errorf("proto = %s, want HTTP/1.1 even for a client offering h2", resp.Proto)
			}

			resp, err = http.Get("http://" + addr + "/health")
			if err != nil {
				t.Fatalf("GET http://%s/health: %v", addr, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("cleartext to the TLS port = %d, want net/http's 400", resp.StatusCode)
			}
			testutil.WaitFor(t, func() bool { return strings.Contains(stderr.String(), "liar: http: TLS handshake error") }, 5*time.Second,
				func() string {
					return fmt.Sprintf("stderr = %q, want net/http's complaint in liar's own prefix", stderr.String())
				})
		})
	}
}

// TestRunServeTLSUnreadableCert checks that a certificate that cannot be loaded
// is the command's error before anything is bound, not a failure at the first
// handshake.
func TestRunServeTLSUnreadableCert(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, stderr, code := run(t, "serve", testutil.Root(t, "examples/minimal/liar.jsonnet"), "--port", "0",
		"--tls-cert", filepath.Join(dir, "missing.pem"), "--tls-key", filepath.Join(dir, "missing-key.pem"))
	if code != 1 || !strings.Contains(stderr, "liar serve: ") || !strings.Contains(stderr, "missing.pem") {
		t.Fatalf("exit %d, stderr %q; want exit 1 and an error naming the file", code, stderr)
	}
	if strings.Contains(stderr, "listening on") {
		t.Errorf("stderr = %q, want nothing bound", stderr)
	}
}

// TestRunServeTLSCANotAnAuthority checks that serve refuses an authority that
// cannot sign before anything is bound. The error names the flag that takes a
// certificate for one name.
func TestRunServeTLSCANotAnAuthority(t *testing.T) {
	caFile, caKeyFile, _ := testutil.WriteCA(t, t.TempDir(), time.Now().Add(24*time.Hour), false)
	_, stderr, code := run(t, "serve", testutil.Root(t, "examples/minimal/liar.jsonnet"), "--port", "0",
		"--tls-ca", caFile, "--tls-ca-key", caKeyFile)
	want := "liar serve: " + caFile + " is not a certificate authority, so --tls-ca cannot sign with it; a certificate for one name goes to --tls-cert\n"
	if code != 1 || stderr != want {
		t.Fatalf("exit %d, stderr %q; want exit 1 and %q", code, stderr, want)
	}
}

// TestMCPRoutesBaseURLUnderTLS checks that under --tls or --tls-ca the routes
// tool gives an https base URL, and that the mock answers there. The URL is the
// twin of the line that serve prints.
func TestMCPRoutesBaseURLUnderTLS(t *testing.T) {
	caFile, caKeyFile, ca := testutil.WriteCA(t, t.TempDir(), time.Now().Add(24*time.Hour), true)
	trustingCA := x509.NewCertPool()
	trustingCA.AddCert(ca)
	tests := []struct {
		name   string
		flags  []string
		client *tls.Config
	}{
		{"--tls", []string{"--tls"}, &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // --tls makes a throwaway certificate nothing could trust
		{"--tls-ca", []string{"--tls-ca", caFile, "--tls-ca-key", caKeyFile}, &tls.Config{RootCAs: trustingCA}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := startMCP(t, append([]string{testutil.Root(t, "examples/minimal/liar.jsonnet"), "-q"}, tt.flags...)...)
			out, _ := s.routes(t)
			if !strings.HasPrefix(out.BaseURL, "https://127.0.0.1:") {
				t.Fatalf("baseURL = %q, want https on loopback", out.BaseURL)
			}
			if !strings.Contains(s.stderr.String(), "listening on "+out.BaseURL) {
				t.Errorf("baseURL %q is not what stderr announced:\n%s", out.BaseURL, s.stderr.String())
			}
			client := &http.Client{Transport: &http.Transport{TLSClientConfig: tt.client}}
			resp, err := client.Get(out.BaseURL + "/health")
			if err != nil {
				t.Fatalf("GET %s/health: %v", out.BaseURL, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("GET %s/health = %d, want 200", out.BaseURL, resp.StatusCode)
			}
		})
	}
}

// TestRunServeTLSCAAnyName checks the point of --tls-ca. A client that trusts
// the authority reaches the mock by a name of its choosing, here as /etc/hosts
// would send it, and verifies the certificate.
func TestRunServeTLSCAAnyName(t *testing.T) {
	caFile, caKeyFile, ca := testutil.WriteCA(t, t.TempDir(), time.Now().Add(24*time.Hour), true)
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	stderr, _ := start(t, "serve", testutil.Root(t, "examples/minimal/liar.jsonnet"), "--port", "0", "-q",
		"--tls-ca", caFile, "--tls-ca-key", caKeyFile)
	addr := boundAddr(t, stderr)

	_, port, _ := net.SplitHostPort(addr)
	for _, name := range []string{"api.example.com", "localhost"} {
		t.Run(name, func(t *testing.T) {
			var dialer net.Dialer
			client := &http.Client{Transport: &http.Transport{
				TLSClientConfig: &tls.Config{RootCAs: roots},
				DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return dialer.DialContext(ctx, network, addr)
				},
			}}
			url := "https://" + net.JoinHostPort(name, port) + "/health"
			resp, err := client.Get(url)
			if err != nil {
				t.Fatalf("GET %s: %v", url, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("GET %s = %d, want 200", url, resp.StatusCode)
			}
			if got := resp.TLS.PeerCertificates[0].DNSNames; len(got) != 1 || got[0] != name {
				t.Errorf("certificate names %v, want [%s]", got, name)
			}
		})
	}
}
