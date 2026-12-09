package tlscert

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// TestSelfSignedCertNamesLoopback checks that the generated certificate is
// valid for every name that reaches loopback, once a client chooses to trust
// it.
func TestSelfSignedCertNamesLoopback(t *testing.T) {
	cert, err := SelfSigned(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert.Leaf)
	for _, name := range []string{"localhost", "127.0.0.1", "::1"} {
		if _, err := cert.Leaf.Verify(x509.VerifyOptions{DNSName: name, Roots: roots}); err != nil {
			t.Errorf("verify for %s: %v", name, err)
		}
	}
}

// TestLoadIssuer checks that the files an Issuer loads from hold an authority
// that can sign and is still valid.
func TestLoadIssuer(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name    string
		write   func(dir string) (cert, key string)
		wantErr string
	}{
		{"an authority", func(dir string) (string, string) {
			c, k, _ := testutil.WriteCA(t, dir, time.Now().Add(24*time.Hour), true)
			return c, k
		}, ""},
		{"a server certificate", func(dir string) (string, string) {
			c, k, _ := testutil.WriteCA(t, dir, time.Now().Add(24*time.Hour), false)
			return c, k
		}, "is not a certificate authority"},
		{"an expired authority", func(dir string) (string, string) {
			c, k, _ := testutil.WriteCA(t, dir, time.Now().Add(-time.Minute), true)
			return c, k
		}, "expired on"},
		{"a missing file", func(dir string) (string, string) {
			return filepath.Join(dir, "missing.pem"), filepath.Join(dir, "missing-key.pem")
		}, "missing.pem"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sub := filepath.Join(dir, fmt.Sprint(i))
			if err := os.Mkdir(sub, 0o700); err != nil {
				t.Fatal(err)
			}
			cert, key := tt.write(sub)
			_, err := LoadIssuer(cert, key, time.Now())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("LoadIssuer = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("LoadIssuer = %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

// TestIssuerCertificate checks that the Issuer signs for the name a client asks
// for, signs it only once, and never signs past the end of the authority.
func TestIssuerCertificate(t *testing.T) {
	caEnd := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	caFile, caKeyFile, ca := testutil.WriteCA(t, t.TempDir(), caEnd, true)
	iss, err := LoadIssuer(caFile, caKeyFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)

	tests := []struct {
		serverName string
		verifyAs   string
	}{
		{"api.example.com", "api.example.com"},
		{"API.Example.com", "api.example.com"},
		{"localhost", "localhost"},
	}
	for _, tt := range tests {
		t.Run(tt.serverName, func(t *testing.T) {
			cert, err := iss.Certificate(&tls.ClientHelloInfo{ServerName: tt.serverName})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cert.Leaf.Verify(x509.VerifyOptions{DNSName: tt.verifyAs, Roots: roots}); err != nil {
				t.Errorf("verify for %s: %v", tt.verifyAs, err)
			}
			if cert.Leaf.NotAfter.After(caEnd) {
				t.Errorf("NotAfter = %s, past the authority's %s", cert.Leaf.NotAfter, caEnd)
			}
			if len(cert.Certificate) != 2 || !bytes.Equal(cert.Certificate[1], ca.Raw) {
				t.Errorf("chain has %d certificates, want the leaf and the authority", len(cert.Certificate))
			}
			again, err := iss.Certificate(&tls.ClientHelloInfo{ServerName: tt.serverName})
			if err != nil {
				t.Fatal(err)
			}
			if again != cert {
				t.Errorf("a second handshake for %s signed a new certificate, want the cached one", tt.serverName)
			}
		})
	}

	for i := range maxIssued + 1 {
		if _, err := iss.Certificate(&tls.ClientHelloInfo{ServerName: fmt.Sprintf("n%d.example.com", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(iss.issued); n > maxIssued {
		t.Errorf("cache holds %d certificates, want at most %d", n, maxIssued)
	}
}
