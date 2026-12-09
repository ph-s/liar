package eval

import (
	"crypto/hmac"
	"crypto/md5"  //nolint:gosec // std.md5 and uuid.v4 are defined as md5
	"crypto/sha1" //nolint:gosec // std.sha1 and uuid.v5 are defined as sha-1
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"strconv"
	"strings"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"

	"github.com/ph-s/liar/internal/jsonkind"
	"github.com/ph-s/liar/internal/jwt"
)

func uuidNatives() []*jsonnet.NativeFunction {
	return []*jsonnet.NativeFunction{
		// The bytes are std.md5(std.toString(seed)) with the version and variant bits
		// set. This is the same hash that rand.* draws from, so a uuid is as stable
		// as any other seeded value. A route could compute it in plain Jsonnet. It
		// has the shape of version 4 because a client that checks ids expects that
		// version. It is not random.
		newNative("uuid.v4", ast.Identifiers{"seed"}, func(args []any) (any, error) {
			var s string
			switch seed := args[0].(type) {
			case float64:
				s = strconv.FormatFloat(seed, 'f', -1, 64) // the same text that std.toString writes
			case string:
				s = seed
			default:
				return nil, fmt.Errorf("seed must be a number or a string, got %s", jsonkind.Of(args[0]))
			}
			sum := md5.Sum([]byte(s)) //nolint:gosec // this is a seeded id, not a digest that anyone trusts
			return formatUUID(sum[:16], 4), nil
		}),
		// RFC 9562 section 5.5 defines the result as the SHA-1 of the namespace's 16
		// bytes followed by the name.
		newNative("uuid.v5", ast.Identifiers{"namespace", "name"}, func(args []any) (any, error) {
			ns, err := stringArg("namespace", args[0])
			if err != nil {
				return nil, err
			}
			nsBytes, err := parseUUID(ns)
			if err != nil {
				return nil, fmt.Errorf("namespace: %w", err)
			}
			name, err := stringArg("name", args[1])
			if err != nil {
				return nil, err
			}
			h := sha1.New() //nolint:gosec // RFC 9562 defines a version 5 uuid as sha-1
			h.Write(nsBytes)
			h.Write([]byte(name))
			return formatUUID(h.Sum(nil)[:16], 5), nil
		}),
	}
}

func formatUUID(b []byte, version byte) string {
	b[6] = b[6]&0x0f | version<<4
	b[8] = b[8]&0x3f | 0x80 // the RFC 9562 variant, 10xx
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func parseUUID(s string) ([]byte, error) {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return nil, fmt.Errorf("%q is not a UUID such as 6ba7b810-9dad-11d1-80b4-00c04fd430c8", s)
	}
	b, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil {
		return nil, fmt.Errorf("%q is not a UUID such as 6ba7b810-9dad-11d1-80b4-00c04fd430c8", s)
	}
	return b, nil
}

var hmacHashes = map[string]func() hash.Hash{
	"sha256": sha256.New,
	"sha384": sha512.New384,
	"sha512": sha512.New,
}

// hmacNative returns the crypto.hmac native. It returns every encoding at once,
// as an object. A webhook provider sends hex (GitHub, Stripe), base64 (Shopify)
// or base64url. Converting between them in Jsonnet means going through an array
// of bytes.
func hmacNative() *jsonnet.NativeFunction {
	return newNative("crypto.hmac", ast.Identifiers{"alg", "key", "message"}, func(args []any) (any, error) {
		alg, err := stringArg("alg", args[0])
		if err != nil {
			return nil, err
		}
		newHash, ok := hmacHashes[alg]
		if !ok {
			return nil, fmt.Errorf("alg %q is not one of sha256, sha384, sha512", alg)
		}
		key, err := bytesArg("key", args[1])
		if err != nil {
			return nil, err
		}
		msg, err := bytesArg("message", args[2])
		if err != nil {
			return nil, err
		}
		m := hmac.New(newHash, key)
		m.Write(msg)
		sum := m.Sum(nil)
		return map[string]any{
			"hex":       hex.EncodeToString(sum),
			"base64":    base64.StdEncoding.EncodeToString(sum),
			"base64url": base64.RawURLEncoding.EncodeToString(sum),
		}, nil
	})
}

// jwtNatives returns the jwt.* natives. They report what is wrong with a token
// as a value, { ok: false, reason }. They report a token that holds as { ok:
// true, header, claims }. Jsonnet cannot catch an error. So a native that
// raised one for a bad token would turn the 401 that a mock means to answer
// into a 500.
//
// What is wrong with the call itself, such as an unusable key or list of
// algorithms, is still an error. That is the mock's bug.
//
// The field is reason, not error, because error is a Jsonnet keyword and
// v.error does not parse.
func (v *VM) jwtNatives() []*jsonnet.NativeFunction {
	return []*jsonnet.NativeFunction{
		newNative("jwt.sign", ast.Identifiers{"claims", "key", "alg", "header"}, func(args []any) (any, error) {
			claims, ok := args[0].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("claims must be an object, got %s", jsonkind.Of(args[0]))
			}
			key, err := bytesArg("key", args[1])
			if err != nil {
				return nil, err
			}
			alg, err := stringArg("alg", args[2])
			if err != nil {
				return nil, err
			}
			header, ok := args[3].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("header must be an object, got %s", jsonkind.Of(args[3]))
			}
			return jwt.Sign(claims, header, key, alg)
		}),
		newNative("jwt.decode", ast.Identifiers{"token"}, func(args []any) (any, error) {
			token, err := stringArg("token", args[0])
			if err != nil {
				return nil, err
			}
			return tokenResult(jwt.Decode(token))
		}),
		newNative("jwt.verify", ast.Identifiers{"token", "key", "algs"}, func(args []any) (any, error) {
			token, err := stringArg("token", args[0])
			if err != nil {
				return nil, err
			}
			key, err := bytesArg("key", args[1])
			if err != nil {
				return nil, err
			}
			algs, err := algsArg(args[2])
			if err != nil {
				return nil, err
			}
			t, err := jwt.Verify(token, key, algs, v.now())
			var bad *jwt.TokenError
			if errors.As(err, &bad) && bad.NotYetValid && v.clock.canAdviseStart() {
				// A token that a real server issued has an nbf in the real past. The
				// default clock, in 2025, is before that nbf, so the token is not yet
				// valid. The hint is added only when the clock can advise it. The rejected
				// alternative is to always add it. That would mislead a user whose clock is
				// already the machine's.
				err = &jwt.TokenError{Reason: bad.Reason + "; to use the machine's time when liar started, serve with --clock start or LIAR_CLOCK=start"}
			}
			return tokenResult(t, err)
		}),
	}
}

// algsArg returns v as a list of algorithm names, or an error if v is not an
// array of strings.
func algsArg(v any) ([]string, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("algs must be an array of algorithm names, got %s", jsonkind.Of(v))
	}
	algs := make([]string, len(list))
	for i, a := range list {
		if algs[i], ok = a.(string); !ok {
			return nil, fmt.Errorf("algs must be an array of algorithm names; element %d is %s", i, jsonkind.Of(a))
		}
	}
	return algs, nil
}

func tokenResult(t *jwt.Token, err error) (any, error) {
	if bad, ok := errors.AsType[*jwt.TokenError](err); ok {
		return map[string]any{"ok": false, "reason": bad.Reason}, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "header": t.Header, "claims": t.Claims}, nil
}
