// Package jwt signs, decodes and verifies compact JSON Web Tokens (RFC 7519)
// over JWS (RFC 7515). It uses only the standard library's crypto. The jwt.*
// natives call it, so a mock can issue bearer tokens and check the ones a
// client sends.
//
// Every signature is deterministic. This lets a mock that signs a token answer
// the same bytes to the same request. HMAC, RSA PKCS #1 v1.5 and Ed25519 are
// deterministic by construction. ECDSA is signed per RFC 6979. RSA-PSS is left
// out because its salt is random, and Go ignores a caller's random source for
// it.
package jwt

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"
)

// Algs lists the algorithms that Sign and Verify support, in the order an
// error message lists them.
var Algs = []string{"HS256", "HS384", "HS512", "RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "EdDSA"}

type family int

const (
	hmacFamily family = iota
	rsaFamily
	ecFamily
	edFamily
)

type algorithm struct {
	family family
	hash   crypto.Hash
	curve  elliptic.Curve // ES only
}

var algorithms = map[string]algorithm{
	"HS256": {hmacFamily, crypto.SHA256, nil},
	"HS384": {hmacFamily, crypto.SHA384, nil},
	"HS512": {hmacFamily, crypto.SHA512, nil},
	"RS256": {rsaFamily, crypto.SHA256, nil},
	"RS384": {rsaFamily, crypto.SHA384, nil},
	"RS512": {rsaFamily, crypto.SHA512, nil},
	"ES256": {ecFamily, crypto.SHA256, elliptic.P256()},
	"ES384": {ecFamily, crypto.SHA384, elliptic.P384()},
	"ES512": {ecFamily, crypto.SHA512, elliptic.P521()},
	"EdDSA": {edFamily, 0, nil},
}

// TokenError says what is wrong with a token. The token can be malformed or
// unsigned. It can be signed with an algorithm or key the caller does not
// accept. It can also be outside its exp or nbf. Any other error from this
// package is the caller's own mistake, such as an unusable key or a bad list of
// algorithms. A mock answers a TokenError with a 401. The mock should fix any
// other error.
type TokenError struct {
	Reason string
	// NotYetValid is true if the token's nbf is after the clock. A caller that
	// knows why the clock reads what it does can then say how to move it.
	NotYetValid bool
}

func (e *TokenError) Error() string { return e.Reason }

func tokenErr(format string, args ...any) error {
	return &TokenError{Reason: fmt.Sprintf(format, args...)}
}

func lookup(alg string) (algorithm, error) {
	a, ok := algorithms[alg]
	if !ok {
		if strings.EqualFold(alg, "none") {
			return algorithm{}, errors.New(`alg "none" is an unsigned token, which liar never makes or accepts`)
		}
		return algorithm{}, fmt.Errorf("alg %q is not one of %s", alg, strings.Join(Algs, ", "))
	}
	return a, nil
}

// Sign returns the compact token for claims, signed with key under alg. The
// header is {"alg", "typ": "JWT"} plus the fields in header. The header
// argument may add fields such as kid or replace typ, but it must not set alg.
// For HS* algorithms, key is the shared secret. For the others, key is a PEM
// private key in PKCS #8 form, in PKCS #1 form for RSA, or in SEC 1 form for
// EC.
func Sign(claims, header map[string]any, key []byte, alg string) (string, error) {
	a, err := lookup(alg)
	if err != nil {
		return "", err
	}
	if _, ok := header["alg"]; ok {
		return "", errors.New("header sets alg; pass the algorithm as alg instead")
	}
	h := map[string]any{"typ": "JWT"}
	maps.Copy(h, header)
	h["alg"] = alg
	hb, err := marshal(h)
	if err != nil {
		return "", fmt.Errorf("header: %w", err)
	}
	cb, err := marshal(claims)
	if err != nil {
		return "", fmt.Errorf("claims: %w", err)
	}
	input := enc(hb) + "." + enc(cb)
	sig, err := sign(a, alg, key, []byte(input))
	if err != nil {
		return "", err
	}
	return input + "." + enc(sig), nil
}

// marshal is json.Marshal without HTML escaping. Other implementations write
// "<" as itself, and a token is not HTML.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func enc(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func digest(h crypto.Hash, msg []byte) []byte {
	w := h.New()
	w.Write(msg)
	return w.Sum(nil)
}

func sign(a algorithm, alg string, key, input []byte) ([]byte, error) {
	if a.family == hmacFamily {
		if err := hmacKey(alg, key); err != nil {
			return nil, err
		}
		return mac(a.hash, key, input), nil
	}
	priv, err := parsePrivate(key)
	if err != nil {
		return nil, err
	}
	switch k := priv.(type) {
	case *rsa.PrivateKey:
		if a.family != rsaFamily {
			return nil, fmt.Errorf("alg %s needs %s, but the key is an RSA private key", alg, keyNeeded(a))
		}
		return rsa.SignPKCS1v15(nil, k, a.hash, digest(a.hash, input))
	case *ecdsa.PrivateKey:
		if a.family != ecFamily || k.Curve != a.curve {
			return nil, fmt.Errorf("alg %s needs %s, but the key is an EC %s private key", alg, keyNeeded(a), k.Curve.Params().Name)
		}
		// A nil random source makes Go sign per RFC 6979. The same key and
		// message then give the same signature.
		der, err := k.Sign(nil, digest(a.hash, input), a.hash)
		if err != nil {
			return nil, err
		}
		var rs struct{ R, S *big.Int }
		if _, err := asn1.Unmarshal(der, &rs); err != nil {
			return nil, err
		}
		size := (k.Curve.Params().BitSize + 7) / 8
		out := make([]byte, 2*size)
		rs.R.FillBytes(out[:size])
		rs.S.FillBytes(out[size:])
		return out, nil
	case ed25519.PrivateKey:
		if a.family != edFamily {
			return nil, fmt.Errorf("alg %s needs %s, but the key is an Ed25519 private key", alg, keyNeeded(a))
		}
		return ed25519.Sign(k, input), nil
	default:
		return nil, fmt.Errorf("key: a %T private key signs none of %s", priv, strings.Join(Algs, ", "))
	}
}

func keyNeeded(a algorithm) string {
	switch a.family {
	case hmacFamily:
		return "a shared secret"
	case rsaFamily:
		return "an RSA key"
	case ecFamily:
		return "an EC " + a.curve.Params().Name + " key"
	default:
		return "an Ed25519 key"
	}
}

func mac(h crypto.Hash, key, msg []byte) []byte {
	newHash := sha256.New
	switch h {
	case crypto.SHA384:
		newHash = sha512.New384
	case crypto.SHA512:
		newHash = sha512.New
	}
	m := hmac.New(newHash, key)
	m.Write(msg)
	return m.Sum(nil)
}

func isPEM(key []byte) bool { return bytes.Contains(key, []byte("-----BEGIN ")) }

// hmacKey returns an error if key is empty or is a PEM key. A PEM key must not
// be an HMAC secret. That is the algorithm-confusion attack: an HS256 token
// "signed" with a server's RSA public key, which anyone who holds the public
// key can forge.
func hmacKey(alg string, key []byte) error {
	if len(key) == 0 {
		return fmt.Errorf("alg %s needs a shared secret, but the key is empty", alg)
	}
	if isPEM(key) {
		return fmt.Errorf("alg %s needs a shared secret, but the key is a PEM key", alg)
	}
	return nil
}

func pemBlock(key []byte) (*pem.Block, error) {
	block, _ := pem.Decode(key)
	if block == nil {
		return nil, errors.New("key: not a PEM block (-----BEGIN ...-----)")
	}
	return block, nil
}

func parsePrivate(key []byte) (crypto.PrivateKey, error) {
	block, err := pemBlock(key)
	if err != nil {
		return nil, err
	}
	var k crypto.PrivateKey
	switch block.Type {
	case "PRIVATE KEY":
		k, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "RSA PRIVATE KEY":
		k, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		k, err = x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, fmt.Errorf("key: a %q PEM block is not a private key (PRIVATE KEY, RSA PRIVATE KEY or EC PRIVATE KEY)", block.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("key: %w", err)
	}
	return k, nil
}

// parsePublic reads the key that verifies a token. The key can be a public key,
// a certificate, or a private key. For a private key, parsePublic uses its
// public half, so a mock that signs and verifies needs only one PEM.
func parsePublic(key []byte) (crypto.PublicKey, error) {
	block, err := pemBlock(key)
	if err != nil {
		return nil, err
	}
	switch block.Type {
	case "PUBLIC KEY":
		k, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("key: %w", err)
		}
		return k, nil
	case "RSA PUBLIC KEY":
		k, err := x509.ParsePKCS1PublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("key: %w", err)
		}
		return k, nil
	case "CERTIFICATE":
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("key: %w", err)
		}
		return c.PublicKey, nil
	}
	if !strings.HasSuffix(block.Type, "PRIVATE KEY") {
		return nil, fmt.Errorf("key: a %q PEM block is not a key (PUBLIC KEY, RSA PUBLIC KEY, CERTIFICATE, or a private key)", block.Type)
	}
	priv, err := parsePrivate(key)
	if err != nil {
		return nil, err
	}
	signer, ok := priv.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("key: a %T has no public key", priv)
	}
	return signer.Public(), nil
}

// Token holds the two decoded JSON objects of a token.
type Token struct {
	Header, Claims map[string]any
	input          string // header.claims, what the signature covers
	sig            []byte
}

// Decode reads a token without verifying it, so the caller can inspect it. If
// Decode cannot read the token, the error is a *TokenError.
func Decode(token string) (*Token, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, tokenErr("malformed token: want three dot-separated parts, got %d", len(parts))
	}
	t := &Token{input: parts[0] + "." + parts[1]}
	var err error
	if t.Header, err = object("header", parts[0]); err != nil {
		return nil, err
	}
	if t.Claims, err = object("claims", parts[1]); err != nil {
		return nil, err
	}
	if t.sig, err = base64.RawURLEncoding.Strict().DecodeString(parts[2]); err != nil {
		return nil, tokenErr("malformed token: the signature is not unpadded base64url")
	}
	return t, nil
}

func object(what, part string) (map[string]any, error) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(part)
	if err != nil {
		return nil, tokenErr("malformed token: the %s is not unpadded base64url", what)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, tokenErr("malformed token: the %s is not JSON", what)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, tokenErr("malformed token: the %s is not a JSON object", what)
	}
	return m, nil
}

// Verify checks the signature of token with key under one of algs. It then
// checks exp and nbf against now, if the token has them, and returns the token.
// If the token is wrong, the error is a *TokenError. If the key or the list of
// algorithms is unusable, the error is some other type. For HS* algorithms, key
// is the shared secret. For the others, key is a PEM public key, certificate or
// private key.
//
// The token names its algorithm, but the caller's algs decide whether that
// algorithm is accepted at all. A key of the wrong kind for the algorithm is a
// rejection, never a reinterpretation. So an HS256 token cannot be checked
// against an RSA public key read as a secret.
func Verify(token string, key []byte, algs []string, now time.Time) (*Token, error) {
	if len(algs) == 0 {
		return nil, errors.New("algs is empty; name the algorithms a token may be signed with, such as ['HS256']")
	}
	for _, alg := range algs {
		if _, err := lookup(alg); err != nil {
			return nil, fmt.Errorf("algs: %w", err)
		}
	}
	if len(key) == 0 {
		return nil, errors.New("key is empty")
	}
	t, err := Decode(token)
	if err != nil {
		return nil, err
	}
	alg, ok := t.Header["alg"].(string)
	if !ok {
		return nil, tokenErr("malformed token: the header has no alg string")
	}
	if strings.EqualFold(alg, "none") {
		return nil, tokenErr(`alg "none": the token is unsigned`)
	}
	if !slices.Contains(algs, alg) {
		return nil, tokenErr("alg %q is not one of the accepted %s", alg, strings.Join(algs, ", "))
	}
	if _, ok := t.Header["crit"]; ok {
		return nil, tokenErr("the header's crit names extensions liar does not understand")
	}
	if err := check(algorithms[alg], alg, key, []byte(t.input), t.sig); err != nil {
		return nil, err
	}
	if err := inTime(t.Claims, now); err != nil {
		return nil, err
	}
	return t, nil
}

var errBadSignature = &TokenError{Reason: "bad signature"}

func check(a algorithm, alg string, key, input, sig []byte) error {
	if a.family == hmacFamily {
		return checkMAC(a, alg, key, input, sig)
	}
	if !isPEM(key) {
		return tokenErr("alg %s needs %s, but the key is a shared secret", alg, keyNeeded(a))
	}
	pub, err := parsePublic(key)
	if err != nil {
		return err
	}
	switch k := pub.(type) {
	case *rsa.PublicKey:
		if a.family != rsaFamily {
			return tokenErr("alg %s needs %s, but the key is an RSA key", alg, keyNeeded(a))
		}
		if rsa.VerifyPKCS1v15(k, a.hash, digest(a.hash, input), sig) != nil {
			return errBadSignature
		}
	case *ecdsa.PublicKey:
		if a.family != ecFamily || k.Curve != a.curve {
			return tokenErr("alg %s needs %s, but the key is an EC %s key", alg, keyNeeded(a), k.Curve.Params().Name)
		}
		if !verifyES(k, a.hash, input, sig) {
			return errBadSignature
		}
	case ed25519.PublicKey:
		if a.family != edFamily {
			return tokenErr("alg %s needs %s, but the key is an Ed25519 key", alg, keyNeeded(a))
		}
		if !ed25519.Verify(k, input, sig) {
			return errBadSignature
		}
	default:
		return fmt.Errorf("key: a %T verifies none of %s", pub, strings.Join(Algs, ", "))
	}
	return nil
}

// checkMAC is check for an HMAC alg. The key is a shared secret.
func checkMAC(a algorithm, alg string, key, input, sig []byte) error {
	if isPEM(key) {
		return tokenErr("alg %s needs a shared secret, but the key is a PEM key", alg)
	}
	if !hmac.Equal(sig, mac(a.hash, key, input)) {
		return errBadSignature
	}
	return nil
}

// verifyES reports whether sig is k's signature of input. It expects the JWS
// form of an ECDSA signature: R then S, each as wide as the curve, not ASN.1.
func verifyES(k *ecdsa.PublicKey, h crypto.Hash, input, sig []byte) bool {
	size := (k.Curve.Params().BitSize + 7) / 8
	if len(sig) != 2*size {
		return false
	}
	r, s := new(big.Int).SetBytes(sig[:size]), new(big.Int).SetBytes(sig[size:])
	return ecdsa.Verify(k, digest(h, input), r, s)
}

// inTime checks exp and nbf against now, each only if the claims carry it.
// RFC 7519 says a token is accepted before exp and from nbf on. There is no
// leeway, because the mock's clock is exact and frozen unless the caller picks
// the real clock.
func inTime(claims map[string]any, now time.Time) error {
	at := float64(now.Unix()) + float64(now.Nanosecond())/1e9
	if v, ok := claims["exp"]; ok {
		exp, ok := numericDate(v)
		if !ok {
			return tokenErr("exp is not a number of seconds")
		}
		if at >= exp {
			return tokenErr("expired at %s; the mock's clock reads %s", instant(exp), now.Format(time.RFC3339Nano))
		}
	}
	if v, ok := claims["nbf"]; ok {
		nbf, ok := numericDate(v)
		if !ok {
			return tokenErr("nbf is not a number of seconds")
		}
		if at < nbf {
			return &TokenError{
				Reason:      fmt.Sprintf("not valid before %s; the mock's clock reads %s", instant(nbf), now.Format(time.RFC3339Nano)),
				NotYetValid: true,
			}
		}
	}
	return nil
}

func numericDate(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func instant(seconds float64) string {
	sec, frac := math.Modf(seconds)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC().Format(time.RFC3339Nano)
}
