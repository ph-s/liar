package jwt

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"
)

// keyPair holds a PEM private key and its public key. The test keys are
// generated once per test binary and never committed. A secret scanner flags a
// private key in the tree, whatever the key is for.
type keyPair struct{ priv, pub []byte }

var testKeys = sync.OnceValue(func() map[string]keyPair {
	out := map[string]keyPair{}
	add := func(name string, priv crypto.Signer) {
		der, err := x509.MarshalPKCS8PrivateKey(priv)
		if err != nil {
			panic(err)
		}
		pubDER, err := x509.MarshalPKIXPublicKey(priv.Public())
		if err != nil {
			panic(err)
		}
		out[name] = keyPair{
			priv: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}),
			pub:  pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}),
		}
	}
	r, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	add("rsa", r)
	for name, curve := range map[string]elliptic.Curve{"p256": elliptic.P256(), "p384": elliptic.P384(), "p521": elliptic.P521()} {
		k, err := ecdsa.GenerateKey(curve, rand.Reader)
		if err != nil {
			panic(err)
		}
		add(name, k)
	}
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	add("ed25519", ed)
	return out
})

var (
	clock = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	b64   = base64.RawURLEncoding.EncodeToString
)

func mustSign(t *testing.T, claims map[string]any, key []byte, alg string) string {
	t.Helper()
	tok, err := Sign(claims, nil, key, alg)
	if err != nil {
		t.Fatalf("Sign %s: %v", alg, err)
	}
	return tok
}

// handMade builds a token from the standard library alone, with the header and
// claims as given. This checks Verify against an implementation that is not
// its own.
func handMade(header, claims string, signer func(input []byte) []byte) string {
	input := b64([]byte(header)) + "." + b64([]byte(claims))
	return input + "." + b64(signer([]byte(input)))
}

func hs256(key []byte) func([]byte) []byte {
	return func(input []byte) []byte {
		m := hmac.New(sha256.New, key)
		m.Write(input)
		return m.Sum(nil)
	}
}

// TestVerifyRFC7515Example checks the HS256 example from RFC 7515 appendix A.1,
// byte for byte. The CRLFs in its JSON stay.
func TestVerifyRFC7515Example(t *testing.T) {
	t.Parallel()
	const token = "eyJ0eXAiOiJKV1QiLA0KICJhbGciOiJIUzI1NiJ9.eyJpc3MiOiJqb2UiLA0KICJleHAiOjEzMDA4MTkzODAsDQogImh0dHA6Ly9leGFtcGxlLmNvbS9pc19yb290Ijp0cnVlfQ.dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk" //nolint:gosec // the RFC 7515 example token, public
	key, err := base64.RawURLEncoding.DecodeString("AyM1SysPpbyDfgZld3umj1qzKObwVMkoqQ-EstJQLr_T-1qS0gZH75aKtMN3Yj0iPS4hcgUuTwjAzZr1Z9CAow")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := Verify(token, key, []string{"HS256"}, time.Unix(1300819379, 0))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if tok.Claims["iss"] != "joe" || tok.Claims["http://example.com/is_root"] != true {
		t.Errorf("claims = %v", tok.Claims)
	}
}

// TestSignInterop checks that a separate implementation accepts what Sign
// makes. It recomputes HS256 with crypto/hmac. It checks each asymmetric
// signature with the standard library's own verify over the signing input.
// Each signature is deterministic.
func TestSignInterop(t *testing.T) {
	t.Parallel()
	keys := testKeys()
	claims := map[string]any{"sub": "u1", "iat": 1735689600.0}
	verifiers := map[string]func(t *testing.T, input, sig []byte){
		"HS256": func(t *testing.T, input, sig []byte) {
			t.Helper()
			if !hmac.Equal(sig, hs256([]byte("secret"))(input)) {
				t.Error("HS256: crypto/hmac computes another signature")
			}
		},
		"RS256": func(t *testing.T, input, sig []byte) {
			t.Helper()
			pub := pubKey(t, keys["rsa"]).(*rsa.PublicKey)
			sum := sha256.Sum256(input)
			if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
				t.Errorf("RS256: %v", err)
			}
		},
		"ES256": func(t *testing.T, input, sig []byte) {
			t.Helper()
			pub := pubKey(t, keys["p256"]).(*ecdsa.PublicKey)
			sum := sha256.Sum256(input)
			if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
				t.Errorf("ES256: crypto/ecdsa rejects the %d-byte signature", len(sig))
			}
		},
		"EdDSA": func(t *testing.T, input, sig []byte) {
			t.Helper()
			if !ed25519.Verify(pubKey(t, keys["ed25519"]).(ed25519.PublicKey), input, sig) {
				t.Error("EdDSA: crypto/ed25519 rejects the signature")
			}
		},
	}
	signWith := map[string][]byte{"HS256": []byte("secret"), "RS256": keys["rsa"].priv, "ES256": keys["p256"].priv, "EdDSA": keys["ed25519"].priv}
	for alg, check := range verifiers {
		t.Run(alg, func(t *testing.T) {
			tok := mustSign(t, claims, signWith[alg], alg)
			if again := mustSign(t, claims, signWith[alg], alg); again != tok {
				t.Errorf("two signatures of one token differ:\n%s\n%s", tok, again)
			}
			parts := strings.Split(tok, ".")
			if parts[0] != b64([]byte(`{"alg":"`+alg+`","typ":"JWT"}`)) {
				t.Errorf("header = %s", parts[0])
			}
			sig, err := base64.RawURLEncoding.DecodeString(parts[2])
			if err != nil {
				t.Fatal(err)
			}
			check(t, []byte(parts[0]+"."+parts[1]), sig)
		})
	}
}

func pubKey(t *testing.T, k keyPair) crypto.PublicKey {
	t.Helper()
	block, _ := pem.Decode(k.pub)
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

// TestRoundTrip checks that every algorithm round-trips through Sign and
// Verify. It verifies with the public key and with the private key that signed.
func TestRoundTrip(t *testing.T) {
	t.Parallel()
	keys := testKeys()
	tests := []struct {
		alg  string
		sign []byte
		pub  []byte
	}{
		{"HS256", []byte("s"), []byte("s")},
		{"HS384", []byte("s"), []byte("s")},
		{"HS512", []byte("s"), []byte("s")},
		{"RS256", keys["rsa"].priv, keys["rsa"].pub},
		{"RS384", keys["rsa"].priv, keys["rsa"].pub},
		{"RS512", keys["rsa"].priv, keys["rsa"].pub},
		{"ES256", keys["p256"].priv, keys["p256"].pub},
		{"ES384", keys["p384"].priv, keys["p384"].pub},
		{"ES512", keys["p521"].priv, keys["p521"].pub},
		{"EdDSA", keys["ed25519"].priv, keys["ed25519"].pub},
	}
	for _, tt := range tests {
		t.Run(tt.alg, func(t *testing.T) {
			tok := mustSign(t, map[string]any{"sub": "u1"}, tt.sign, tt.alg)
			for _, key := range [][]byte{tt.pub, tt.sign} {
				got, err := Verify(tok, key, []string{tt.alg}, clock)
				if err != nil {
					t.Fatalf("Verify: %v", err)
				}
				if got.Claims["sub"] != "u1" || got.Header["alg"] != tt.alg {
					t.Errorf("token = %+v", got)
				}
			}
		})
	}
}

// TestVerifyRejects checks each way Verify refuses a token. Each refusal is a
// *TokenError that names the reason. A mock turns it into a 401.
func TestVerifyRejects(t *testing.T) {
	t.Parallel()
	keys := testKeys()
	secret := []byte("secret")
	good := mustSign(t, map[string]any{"sub": "u1"}, secret, "HS256")
	parts := strings.Split(good, ".")
	rsaTok := mustSign(t, map[string]any{"sub": "u1"}, keys["rsa"].priv, "RS256")
	es256 := mustSign(t, map[string]any{}, keys["p256"].priv, "ES256")
	at := func(claims string) string { return handMade(`{"alg":"HS256"}`, claims, hs256(secret)) }

	tests := []struct {
		name  string
		token string
		key   []byte
		algs  []string
		want  string
	}{
		{"alg none", b64([]byte(`{"alg":"none"}`)) + "." + parts[1] + ".", secret, []string{"HS256"}, `alg "none": the token is unsigned`},
		{"alg None in another case", handMade(`{"alg":"None"}`, `{}`, func([]byte) []byte { return nil }), secret, []string{"HS256"}, `alg "none"`},
		{"an algorithm the caller does not accept", good, secret, []string{"HS512"}, `alg "HS256" is not one of the accepted HS512`},
		{
			// The confusion attack. The token is HS256 and its "secret" is the
			// server's RSA public key, which anyone can read.
			"an HS256 token signed with the RSA public key, RS256 accepted",
			handMade(`{"alg":"HS256"}`, `{"sub":"admin"}`, hs256(keys["rsa"].pub)), keys["rsa"].pub, []string{"RS256"},
			`alg "HS256" is not one of the accepted RS256`,
		},
		{
			"the same, with HS256 also accepted",
			handMade(`{"alg":"HS256"}`, `{"sub":"admin"}`, hs256(keys["rsa"].pub)), keys["rsa"].pub, []string{"RS256", "HS256"},
			"alg HS256 needs a shared secret, but the key is a PEM key",
		},
		{"an RS256 token checked with a shared secret", rsaTok, secret, []string{"RS256"}, "alg RS256 needs an RSA key, but the key is a shared secret"},
		{"an RS256 token checked with an EC key", rsaTok, keys["p256"].pub, []string{"RS256"}, "alg RS256 needs an RSA key, but the key is an EC P-256 key"},
		{"an ES256 token checked with a P-384 key", es256, keys["p384"].pub, []string{"ES256"}, "alg ES256 needs an EC P-256 key, but the key is an EC P-384 key"},
		{"an ES256 token checked with an RSA key", es256, keys["rsa"].pub, []string{"ES256"}, "alg ES256 needs an EC P-256 key, but the key is an RSA key"},
		{"a bad HMAC signature", good, []byte("other"), []string{"HS256"}, "bad signature"},
		{"claims changed after signing", parts[0] + "." + b64([]byte(`{"sub":"admin"}`)) + "." + parts[2], secret, []string{"HS256"}, "bad signature"},
		{"a bad RSA signature", rsaTok[:len(rsaTok)-4] + "AAAA", keys["rsa"].pub, []string{"RS256"}, "bad signature"},
		{"an ECDSA signature of the wrong length", es256 + "AAAA", keys["p256"].pub, []string{"ES256"}, "bad signature"},
		{"two parts", parts[0] + "." + parts[1], secret, []string{"HS256"}, "malformed token: want three dot-separated parts, got 2"},
		{"four parts", good + ".x", secret, []string{"HS256"}, "malformed token: want three dot-separated parts, got 4"},
		{"a header that is not base64url", "!!." + parts[1] + "." + parts[2], secret, []string{"HS256"}, "malformed token: the header is not unpadded base64url"},
		{"padded base64url", parts[0] + "=." + parts[1] + "." + parts[2], secret, []string{"HS256"}, "malformed token: the header is not unpadded base64url"},
		{"a header that is not JSON", b64([]byte("alg")) + "." + parts[1] + "." + parts[2], secret, []string{"HS256"}, "malformed token: the header is not JSON"},
		{"a header that is an array", b64([]byte(`["HS256"]`)) + "." + parts[1] + "." + parts[2], secret, []string{"HS256"}, "malformed token: the header is not a JSON object"},
		{"claims that are not an object", at(`"u1"`), secret, []string{"HS256"}, "malformed token: the claims is not a JSON object"},
		{"a header without alg", handMade(`{"typ":"JWT"}`, `{}`, hs256(secret)), secret, []string{"HS256"}, "malformed token: the header has no alg string"},
		{"a signature that is not base64url", parts[0] + "." + parts[1] + ".!!", secret, []string{"HS256"}, "malformed token: the signature is not unpadded base64url"},
		{"a crit header", handMade(`{"alg":"HS256","crit":["exp"]}`, `{}`, hs256(secret)), secret, []string{"HS256"}, "crit"},
		{"expired before the clock", at(`{"exp":1735689599}`), secret, []string{"HS256"}, "expired at 2024-12-31T23:59:59Z; the mock's clock reads 2025-01-01T00:00:00Z"},
		{"expired at the clock exactly", at(`{"exp":1735689600}`), secret, []string{"HS256"}, "expired at 2025-01-01T00:00:00Z"},
		{"not valid yet by the clock", at(`{"nbf":1735689601}`), secret, []string{"HS256"}, "not valid before 2025-01-01T00:00:01Z; the mock's clock reads 2025-01-01T00:00:00Z"},
		{"an exp that is not a number", at(`{"exp":"tomorrow"}`), secret, []string{"HS256"}, "exp is not a number of seconds"},
		{"an nbf that is not a number", at(`{"nbf":null}`), secret, []string{"HS256"}, "nbf is not a number of seconds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Verify(tt.token, tt.key, tt.algs, clock)
			var bad *TokenError
			if !errors.As(err, &bad) {
				t.Fatalf("Verify = %v, want a *TokenError", err)
			}
			if !strings.Contains(bad.Reason, tt.want) {
				t.Errorf("reason = %q, want %q", bad.Reason, tt.want)
			}
			if wantNotYet := strings.HasPrefix(tt.want, "not valid before"); bad.NotYetValid != wantNotYet {
				t.Errorf("NotYetValid = %v, want %v", bad.NotYetValid, wantNotYet)
			}
		})
	}
}

// TestVerifyAcceptsInsideTheWindow checks that Verify accepts a token inside
// its window: exp after the clock, or nbf at the clock. A token with neither
// has no window.
func TestVerifyAcceptsInsideTheWindow(t *testing.T) {
	t.Parallel()
	secret := []byte("secret")
	for _, claims := range []string{`{"exp":1735689601}`, `{"nbf":1735689600}`, `{"exp":1735689601,"nbf":1735689600}`, `{}`} {
		tok := handMade(`{"alg":"HS256"}`, claims, hs256(secret))
		if _, err := Verify(tok, secret, []string{"HS256"}, clock); err != nil {
			t.Errorf("%s: %v", claims, err)
		}
	}
}

// TestCallerErrors checks that a mistake in the call, not in the token, is an
// ordinary error. It is a bug in the mock, so it is not a 401.
func TestCallerErrors(t *testing.T) {
	t.Parallel()
	keys := testKeys()
	good := mustSign(t, map[string]any{}, []byte("s"), "HS256")
	rsaTok := mustSign(t, map[string]any{}, keys["rsa"].priv, "RS256")
	tests := []struct {
		name string
		call func() error
		want string
	}{
		{"no algorithms", func() error { _, err := Verify(good, []byte("s"), nil, clock); return err }, "algs is empty"},
		{"none among the algorithms", func() error { _, err := Verify(good, []byte("s"), []string{"none"}, clock); return err }, `alg "none" is an unsigned token`},
		{"an unknown algorithm", func() error { _, err := Verify(good, []byte("s"), []string{"PS256"}, clock); return err }, `alg "PS256" is not one of`},
		{"an empty key", func() error { _, err := Verify(good, nil, []string{"HS256"}, clock); return err }, "key is empty"},
		{"a PEM key that does not parse", func() error {
			_, err := Verify(rsaTok, []byte("-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"), []string{"RS256"}, clock)
			return err
		}, "key: "},
		{"a PEM block that is no key", func() error {
			_, err := Verify(rsaTok, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: []byte{1}}), []string{"RS256"}, clock)
			return err
		}, `a "CERTIFICATE REQUEST" PEM block is not a key`},
		{"sign with an unknown algorithm", func() error { _, err := Sign(nil, nil, []byte("s"), "PS256"); return err }, `alg "PS256" is not one of`},
		{"sign with none", func() error { _, err := Sign(nil, nil, []byte("s"), "none"); return err }, `alg "none" is an unsigned token`},
		{"sign RS256 with an EC key", func() error { _, err := Sign(nil, nil, keys["p256"].priv, "RS256"); return err }, "alg RS256 needs an RSA key, but the key is an EC P-256 private key"},
		{"sign ES384 with a P-256 key", func() error { _, err := Sign(nil, nil, keys["p256"].priv, "ES384"); return err }, "alg ES384 needs an EC P-384 key"},
		{"sign with a public key", func() error { _, err := Sign(nil, nil, keys["rsa"].pub, "RS256"); return err }, `a "PUBLIC KEY" PEM block is not a private key`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			var bad *TokenError
			if err == nil || errors.As(err, &bad) {
				t.Fatalf("err = %v, want a caller error", err)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %q, want %q", err, tt.want)
			}
		})
	}
}
