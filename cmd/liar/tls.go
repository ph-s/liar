package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"time"

	"github.com/ph-s/liar/internal/tlscert"
)

// tlsConfig returns the listener's TLS configuration, or nil to serve
// cleartext. It prepares the certificate here, before the port is bound.
// --tls-cert loads a pair, --tls generates a certificate, and --tls-ca loads an
// issuer that signs on demand. A missing or mismatched file then fails the
// command, not the first handshake.
func (sf *serveFlags) tlsConfig() (*tls.Config, error) {
	cfg := &tls.Config{
		// HTTP/1.1 only. TLS changes the transport and nothing else, so what
		// -v prints, the CONNECT handling and every systest read the same as
		// in cleartext. net/http would otherwise negotiate HTTP/2.
		NextProtos: []string{"http/1.1"},
	}
	var cert tls.Certificate
	var err error
	switch {
	case sf.tlsCA != "":
		iss, err := tlscert.LoadIssuer(sf.tlsCA, sf.tlsCAKey, time.Now())
		if _, ok := errors.AsType[*tlscert.NotAuthorityError](err); ok {
			return nil, fmt.Errorf("%w, so --tls-ca cannot sign with it; a certificate for one name goes to --tls-cert", err)
		}
		if err != nil {
			return nil, err
		}
		cfg.GetCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, err := iss.Certificate(hello)
			if err != nil {
				return nil, fmt.Errorf("--tls-ca: %w", err)
			}
			return cert, nil
		}
		return cfg, nil
	case sf.tlsCert != "":
		cert, err = tls.LoadX509KeyPair(sf.tlsCert, sf.tlsKey)
	case sf.tls:
		cert, err = tlscert.SelfSigned(time.Now())
		if err != nil {
			err = fmt.Errorf("--tls: %w", err)
		}
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cfg.Certificates = []tls.Certificate{cert}
	return cfg, nil
}
