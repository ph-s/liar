// Package tlscert makes the certificates that liar serves https with. It
// generates one for loopback. It can also sign one for each name a client asks
// for, from a certificate authority that the user brings. Nothing is written to
// disk. What the package makes lives in memory for the run.
package tlscert

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"
)

// SelfSigned returns a certificate for loopback, generated for each run. It
// lets a client that insists on https reach the mock with verification off
// (curl -k). A certificate meant to be trusted is one that the user brings, or
// one signed from the user's own authority (Issuer). Its names are localhost,
// 127.0.0.1 and ::1, the addresses a mock listens on by default.
func SelfSigned(now time.Time) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generating a key: %w", err)
	}
	template, err := serverTemplate(now, now.Add(365*24*time.Hour), "localhost", "127.0.0.1", "::1")
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generating a serial: %w", err)
	}
	// Its own issuer, so a client can trust it by adding it as a root.
	template.IsCA = true
	template.BasicConstraintsValid = true
	template.KeyUsage |= x509.KeyUsageCertSign
	cert, err := signCert(template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("creating the certificate: %w", err)
	}
	cert.PrivateKey = key
	return cert, nil
}

// serverTemplate returns a server certificate template for names, each a DNS
// name or an IP address. The certificate is valid until notAfter.
func serverTemplate(now, notAfter time.Time, names ...string) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "liar"},
		// An hour back absorbs a client clock that runs slightly behind.
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    notAfter,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			t.IPAddresses = append(t.IPAddresses, ip)
		} else {
			t.DNSNames = append(t.DNSNames, name)
		}
	}
	return t, nil
}

// signCert signs template with the key of parent. It returns the result as a
// chain of one, with Leaf set and no private key.
func signCert(template, parent *x509.Certificate, pub any, signer crypto.Signer) (tls.Certificate, error) {
	der, err := x509.CreateCertificate(rand.Reader, template, parent, pub, signer)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, Leaf: leaf}, nil
}

// Issuer signs a certificate for whatever name a client asks for, from a
// certificate authority that the user brings. The user trusts that authority
// once, as mkcert -install does. Then any name pointed at the mock verifies,
// such as api.example.com through /etc/hosts, as much as localhost. The
// authority's files belong to the user. What the Issuer signs lives in memory
// for the run.
type Issuer struct {
	ca    *x509.Certificate
	caKey crypto.Signer
	// One key serves every name. The certificates differ only in the names
	// they carry, and a new key for each handshake buys nothing for a mock.
	key *ecdsa.PrivateKey

	mu     sync.Mutex
	issued map[string]*tls.Certificate
}

// issuedValidity is how long a signed certificate lasts. The Issuer reissues it
// before then, so a long run never serves an expired one. A week keeps a
// certificate that a client saw recently the same one.
const issuedValidity = 7 * 24 * time.Hour

// maxIssued is the largest size of the cache. The name comes from the client.
// Without a bound, a client that sends a new name for each handshake would grow
// the cache forever. Clearing it costs only one signature per name on the next
// handshake.
const maxIssued = 1000

// NotAuthorityError reports a certificate that was given as an authority but
// cannot sign certificates.
type NotAuthorityError struct{ File string }

func (e *NotAuthorityError) Error() string {
	return e.File + " is not a certificate authority"
}

// LoadIssuer reads the authority in certFile and keyFile. The authority must be
// able to sign and must still be valid at now.
func LoadIssuer(certFile, keyFile string, now time.Time) (*Issuer, error) {
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	ca := pair.Leaf
	// A KeyUsage of zero places no restriction. The default CA of openssl has
	// none.
	if !ca.IsCA || (ca.KeyUsage != 0 && ca.KeyUsage&x509.KeyUsageCertSign == 0) {
		return nil, &NotAuthorityError{File: certFile}
	}
	if now.After(ca.NotAfter) {
		return nil, fmt.Errorf("%s expired on %s", certFile, ca.NotAfter.Format(time.DateOnly))
	}
	caKey, ok := pair.PrivateKey.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("%s: the key cannot sign", keyFile)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generating a key: %w", err)
	}
	return &Issuer{ca: ca, caKey: caKey, key: key, issued: map[string]*tls.Certificate{}}, nil
}

// Certificate is the GetCertificate function for a tls.Config. It returns the
// certificate for the name that the client asked for. It signs the certificate
// on first use and caches it.
func (iss *Issuer) Certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := strings.ToLower(hello.ServerName)
	if name == "" {
		// There is no SNI, so the client connected by IP address. That is the
		// name it will check the certificate against.
		addr, ok := hello.Conn.LocalAddr().(*net.TCPAddr)
		if !ok {
			return nil, errors.New("the client named no host and the connection has no IP address")
		}
		name = addr.IP.String()
	}
	now := time.Now()

	iss.mu.Lock()
	defer iss.mu.Unlock()
	if cert, ok := iss.issued[name]; ok && now.Before(cert.Leaf.NotAfter.Add(-time.Hour)) {
		return cert, nil
	}
	cert, err := iss.sign(name, now)
	if err != nil {
		return nil, err
	}
	if len(iss.issued) >= maxIssued {
		clear(iss.issued)
	}
	iss.issued[name] = cert
	return cert, nil
}

func (iss *Issuer) sign(name string, now time.Time) (*tls.Certificate, error) {
	notAfter := now.Add(issuedValidity)
	if iss.ca.NotAfter.Before(notAfter) {
		// A client would refuse the chain past the end of the authority anyway.
		notAfter = iss.ca.NotAfter
	}
	template, err := serverTemplate(now, notAfter, name)
	if err != nil {
		return nil, fmt.Errorf("signing for %s: %w", name, err)
	}
	cert, err := signCert(template, iss.ca, &iss.key.PublicKey, iss.caKey)
	if err != nil {
		return nil, fmt.Errorf("signing for %s: %w", name, err)
	}
	// The authority is sent too. A client that trusts a root above it, not the
	// authority itself, can then still build the chain.
	cert.Certificate = append(cert.Certificate, iss.ca.Raw)
	cert.PrivateKey = iss.key
	return &cert, nil
}
