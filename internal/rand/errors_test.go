package rand

import (
	"math"
	"strings"
	"testing"
)

// TestErrorsNameTheRealProblem checks that each error names what the caller got
// wrong, not the n that the arithmetic needed. A route author wrote an empty
// list or lo > hi, and neither is an "n".
func TestErrorsNameTheRealProblem(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		call    func() error
		want    string
		notWant string
	}{
		{"pick from an empty list", func() error { _, err := Pick(1, nil); return err }, "list is empty", "n must be"},
		{"pick from an empty array", func() error { _, err := Pick(1, []any{}); return err }, "list is empty", "n must be"},
		{"between with lo above hi", func() error { _, err := Between(1, 5, 2); return err }, "lo (5) is greater than hi (2)", "n must be"},
		{"between with a fractional bound", func() error { _, err := Between(1, 0.5, 3); return err }, "whole numbers", "n must be"},
		{"int with zero", func() error { _, err := Int(1, 0); return err }, "n must be positive, got 0", ""},
		{"int with a negative", func() error { _, err := Int(1, -3); return err }, "n must be positive, got -3", ""},
		{"int with a fractional n", func() error { _, err := Int(1, 2.5); return err }, "n must be a whole number, got 2.5", ""},
		{"int with NaN", func() error { _, err := Int(1, math.NaN()); return err }, "n must be a whole number", ""},
		{"int past what is exact", func() error { _, err := Int(1, 1e19); return err }, "n must be at most", ""},
		{"int with infinity", func() error { _, err := Int(1, math.Inf(1)); return err }, "n must be at most", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
			if tt.notWant != "" && strings.Contains(err.Error(), tt.notWant) {
				t.Fatalf("err = %q, want no %q: that is the arithmetic's word, not the caller's mistake", err, tt.notWant)
			}
		})
	}
}

// TestEdgesStillWork checks that input that was valid stays valid, at the
// edges next to the new checks.
func TestEdgesStillWork(t *testing.T) {
	t.Parallel()
	if v, err := Int(1, 1); err != nil || v != 0 {
		t.Errorf("Int(1, 1) = %v, %v, want 0", v, err)
	}
	if v, err := Between(1, 3, 3); err != nil || v != 3 {
		t.Errorf("Between(1, 3, 3) = %v, %v, want 3", v, err)
	}
	if v, err := Between(1, -2, 2); err != nil || v < -2 || v > 2 {
		t.Errorf("Between(1, -2, 2) = %v, %v", v, err)
	}
	if v, err := Pick(1, []any{"only"}); err != nil || v != "only" {
		t.Errorf("Pick(1, [only]) = %v, %v", v, err)
	}
	if _, err := Int(1, 1<<53); err != nil {
		t.Errorf("Int(1, 2^53) = %v", err)
	}
}
