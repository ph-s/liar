package main

import (
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// loadBound is the longest that a load stopped by --timeout may take to return,
// against the 100ms timeout the tests set. The value is generous for a loaded
// CI machine. The router it is applied to would otherwise run for minutes.
const loadBound = 5 * time.Second

// TestLoadingIsBoundedByTimeout checks that --timeout stops a router that loops
// while it loads, in the commands that only load it. It stops that loop as it
// stops a loop in a route while serving. The command exits 4, as it does for an
// evaluation that ran past the timeout.
func TestLoadingIsBoundedByTimeout(t *testing.T) {
	router := testutil.Root(t, "testdata/routers/load-forever.jsonnet")
	type result struct {
		stdout, stderr string
		code           int
	}
	done := make(chan result, 1)
	go func() {
		stdout, stderr, code := run(t, "routes", "--timeout", "100ms", router)
		done <- result{stdout, stderr, code}
	}()
	select {
	case r := <-done:
		if r.code != 4 {
			t.Fatalf("exit %d, want 4; stdout %q stderr %q", r.code, r.stdout, r.stderr)
		}
		if !strings.Contains(r.stderr, "liar routes: the router did not finish loading within 100ms") {
			t.Errorf("stderr %q, want it to say the load did not finish within 100ms", r.stderr)
		}
	case <-time.After(loadBound):
		t.Fatalf("did not return within %s of a 100ms --timeout", loadBound)
	}
}
