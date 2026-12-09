package loader

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ph-s/liar/internal/eval"
)

// readHidden lists the hidden top-level fields that liar reads from a router.
// Every other hidden field is the author's own, and liar never reads it. So a
// misspelt name is silently ignored: a `check::` that never runs passes in CI.
var readHidden = []string{"store", "checks", eval.OnErrorField}

// hiddenTypos returns a warning for each hidden field that differs from one of
// readHidden only in its case or by one edit. An edit is a letter added,
// dropped or changed, or two neighbours swapped. The warning names the field
// that the author probably meant.
//
// It allows one edit, not the two that Nearest allows for an unknown native.
// Routers often have their own hidden helpers, and `state::` is two edits from
// `store`. A warning makes `liar check` exit 3, so a near miss would fail the
// author's CI over a field that was never a typo.
func hiddenTypos(vm *eval.VM, timeout time.Duration) []string {
	ctx, cancel := eval.WithTimeout(context.Background(), timeout)
	defer cancel()
	// RouteTable has already evaluated the same object, so the load has
	// already reported any error. Returning no warnings loses nothing.
	names, err := vm.HiddenFields(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range names {
		if slices.Contains(readHidden, name) {
			continue
		}
		for _, want := range readHidden {
			if editsApart(strings.ToLower(name), strings.ToLower(want)) <= 1 {
				out = append(out, fmt.Sprintf("hidden field %q is not one liar reads; did you mean %q? liar reads store::, checks:: and onError::, and any other hidden field is the router's own", name+"::", want+"::"))
				break
			}
		}
	}
	return out
}

// editsApart returns the optimal string alignment distance between a and b.
// This is the fewest edits that turn one into the other. An edit adds, drops
// or changes a letter, or swaps two neighbours. A swap counts as one edit
// because it is one slip of the hand.
func editsApart(a, b string) int {
	x, y := []rune(a), []rune(b)
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(x)][len(y)]
}
