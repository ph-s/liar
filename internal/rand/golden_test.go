package rand

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// TestGoldenValues checks this package's port against testdata/golden.json.
// The file was captured once, by evaluating examples/reference/lib/rand.libsonnet
// directly (`liar eval`) over a wide range of seeds:
//   - 0 and 1, the boundary
//   - small ids
//   - values around the int32 boundary (2147483646..4294967296). The modulus
//     in Derive is 2147483647, and record ids in a large suite can exceed it.
//   - 3013 and 310100, real ids from the committed fixtures in examples/crm
//
// The test does not re-derive the values, because that would make it
// tautological. A mismatch means this port has diverged from the Jsonnet it
// replaces. The engine cannot afford that anywhere.
func TestGoldenValues(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Between map[string]struct {
			Lo0Hi9   float64 `json:"lo0hi9"`
			Lo10Hi20 float64 `json:"lo10hi20"`
			LoNeg5_5 float64 `json:"lo_neg5_5"`
		} `json:"between"`
		DeriveBySalt map[string]struct {
			S1, S2, S3, S4 float64
		} `json:"derive_by_salt"`
		IntByN map[string]struct {
			N1, N10, N100, NBig float64
		} `json:"int_by_n"`
		Pick map[string]string `json:"pick"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("decoding testdata/golden.json: %v", err)
	}

	seeds := make([]float64, 0, len(golden.IntByN))
	for k := range golden.IntByN {
		var s float64
		if _, err := fmt.Sscanf(k, "%f", &s); err != nil {
			t.Fatalf("seed key %q is not a number: %v", k, err)
		}
		seeds = append(seeds, s)
	}
	if len(seeds) < 20 {
		t.Fatalf("testdata/golden.json carries only %d seeds: this is meant to be a wide range", len(seeds))
	}

	list := []any{"a", "b", "c", "d", "e", "f", "g"}

	for _, seed := range seeds {
		key := formatKey(seed)

		wantInt := golden.IntByN[key]
		for _, tc := range []struct {
			n    float64
			want float64
		}{
			{1, wantInt.N1}, {10, wantInt.N10}, {100, wantInt.N100}, {2147483647, wantInt.NBig},
		} {
			got, err := Int(seed, tc.n)
			if err != nil {
				t.Errorf("Int(%v, %v): %v", seed, tc.n, err)
				continue
			}
			if got != tc.want {
				t.Errorf("Int(%v, %v) = %v, want %v", seed, tc.n, got, tc.want)
			}
		}

		wantDerive := golden.DeriveBySalt[key]
		for _, tc := range []struct {
			salt float64
			want float64
		}{
			{1, wantDerive.S1}, {2, wantDerive.S2}, {3, wantDerive.S3}, {4, wantDerive.S4},
		} {
			got, err := Derive(seed, tc.salt)
			if err != nil {
				t.Errorf("Derive(%v, %v): %v", seed, tc.salt, err)
				continue
			}
			if got != tc.want {
				t.Errorf("Derive(%v, %v) = %v, want %v", seed, tc.salt, got, tc.want)
			}
		}

		wantBetween := golden.Between[key]
		for _, tc := range []struct {
			lo, hi float64
			want   float64
		}{
			{0, 9, wantBetween.Lo0Hi9}, {10, 20, wantBetween.Lo10Hi20}, {-5, 5, wantBetween.LoNeg5_5},
		} {
			got, err := Between(seed, tc.lo, tc.hi)
			if err != nil {
				t.Errorf("Between(%v, %v, %v): %v", seed, tc.lo, tc.hi, err)
				continue
			}
			if got != tc.want {
				t.Errorf("Between(%v, %v, %v) = %v, want %v", seed, tc.lo, tc.hi, got, tc.want)
			}
		}

		gotPick, err := Pick(seed, list)
		if err != nil {
			t.Errorf("Pick(%v, ...): %v", seed, err)
			continue
		}
		if gotPick != golden.Pick[key] {
			t.Errorf("Pick(%v, ...) = %v, want %v", seed, gotPick, golden.Pick[key])
		}
	}
}

// formatKey mirrors how the Jsonnet generator of the golden fixture keyed its
// maps. It renders std.toString(seed) for a whole-number float64, which never
// has a decimal point. The hashHex8 function in this package depends on
// matching that rendering exactly.
func formatKey(seed float64) string {
	return fmt.Sprintf("%d", int64(seed))
}
