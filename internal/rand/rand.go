package rand

import (
	"crypto/md5" //nolint:gosec // std.md5 is the hash the draw is defined as
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
)

// maxN is the largest n that Int accepts. Past 2^53 a float64 no longer holds
// every integer, so the modulus below would differ from the one the caller
// asked for.
const maxN = 1 << 53

// Int returns a hash of seed as an integer in [0, n). Both seed and n arrive as
// float64, which is how every value crosses std.native. The n must be a
// positive whole number no larger than 2^53. The seed has no such limit. Int
// refuses a fractional n instead of truncating it, because truncating would
// silently return a different range from the one the caller asked for.
//
// The arithmetic is
// std.parseHex(std.substr(std.md5(std.toString(seed)), 0, 8)) % n.
// In go-jsonnet, std.toString(number) is strconv.FormatFloat(v, 'f', -1, 64).
// Int calls that exact function instead of approximating it. A hand-written
// formatter could silently diverge here on a seed with odd precision or a very
// large seed.
func Int(seed, n float64) (float64, error) {
	switch {
	case n != math.Trunc(n): // also NaN
		return 0, fmt.Errorf("n must be a whole number, got %v", n)
	case n <= 0:
		return 0, fmt.Errorf("n must be positive, got %v", n)
	case n > maxN:
		return 0, fmt.Errorf("n must be at most %d, got %v", int64(maxN), n)
	}
	hash := hashHex8(seed)
	// The hash is always exactly 8 hex characters (4 bytes of an md5 digest).
	// It always fits a uint32, so ParseUint cannot fail on it.
	parsed, err := strconv.ParseUint(hash, 16, 64)
	if err != nil {
		return 0, fmt.Errorf("internal error: hash %q did not parse as hex: %w", hash, err)
	}
	return float64(parsed % uint64(n)), nil
}

// hashHex8 returns std.substr(std.md5(std.toString(seed)), 0, 8). That is the
// leading 8 hex characters (4 bytes) of the md5 digest of seed. It formats
// seed the same way std.toString renders a number.
func hashHex8(seed float64) string {
	s := strconv.FormatFloat(seed, 'f', -1, 64)
	sum := md5.Sum([]byte(s))          //nolint:gosec // see the import
	return hex.EncodeToString(sum[:4]) // 4 bytes = 8 hex characters
}

// Derive returns an independent sub-seed, so two fields of one record that
// draw from the same base seed do not move together. It salts the seed as
// seed*1000003+salt before hashing. The number 1000003 has no special meaning.
// It is only large and prime enough to spread salted seeds apart.
func Derive(seed, salt float64) (float64, error) {
	v, err := Int(seed*1000003+salt, 2147483647)
	if err != nil {
		return 0, fmt.Errorf("derive: %w", err)
	}
	return v, nil
}

// Pick returns one element of list, chosen by seed. The list is []any because
// it crosses std.native as a manifested Jsonnet array. This package does not
// look at the elements.
func Pick(seed float64, list []any) (any, error) {
	if len(list) == 0 {
		return nil, fmt.Errorf("pick: list is empty, so there is nothing to pick from")
	}
	i, err := Int(seed, float64(len(list)))
	if err != nil {
		return nil, fmt.Errorf("pick: %w", err)
	}
	return list[int(i)], nil
}

// Between returns an integer in [lo, hi], including both ends.
func Between(seed, lo, hi float64) (float64, error) {
	if lo != math.Trunc(lo) || hi != math.Trunc(hi) { // also NaN
		return 0, fmt.Errorf("between: lo and hi must be whole numbers, got lo=%v hi=%v", lo, hi)
	}
	if lo > hi {
		return 0, fmt.Errorf("between: lo (%v) is greater than hi (%v)", lo, hi)
	}
	v, err := Int(seed, hi-lo+1)
	if err != nil {
		return 0, fmt.Errorf("between: %w", err)
	}
	return lo + v, nil
}
