package server

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// req.count over a sequence of requests on one server. Only a request that
// reaches a route takes a number. The count per route includes every method.
// The count per method uses the method that req.method reports, so a HEAD
// request that a GET handler answers is counted as HEAD.
func TestCountNumbersTheRequestsThatReachARoute(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	count := func(server, route, method int) string {
		return fmt.Sprintf(`{"server":%d,"route":%d,"method":%d}`, server, route, method)
	}
	runSteps(t, s, []step{
		{name: "first", method: "GET", target: "/count/1", wantStatus: 200, wantBody: count(1, 1, 1)},
		{name: "same route, other param", method: "GET", target: "/count/2", wantStatus: 200, wantBody: count(2, 2, 2)},
		{name: "same route, other method", method: "POST", target: "/count/1", body: `{}`, wantStatus: 200, wantBody: count(3, 3, 1)},
		{name: "another route", method: "GET", target: "/count-other", wantStatus: 200, wantBody: count(4, 1, 1)},
		{name: "404 takes no number", method: "GET", target: "/nope", wantStatus: 404, wantContains: []string{"no route"}},
		{name: "405 takes no number", method: "DELETE", target: "/count/1", wantStatus: 405, wantContains: []string{"does not allow"}},
		{name: "400 takes no number", method: "POST", target: "/count/1", body: `{`, wantStatus: 400, wantContains: []string{"not valid JSON"}},
		{name: "after the client errors", method: "GET", target: "/count/1", wantStatus: 200, wantBody: count(5, 4, 3)},
	})

	w := doStep(t, s, step{method: "HEAD", target: "/count/1"})
	if w.Code != 200 {
		t.Fatalf("HEAD = %d", w.Code)
	}
	runSteps(t, s, []step{
		{name: "the HEAD was counted as HEAD", method: "GET", target: "/count/1", wantStatus: 200, wantBody: count(7, 6, 4)},
	})
}

// Writers that race on one record lose commits and are evaluated again. Each
// still answers with the number that it was given once, so the numbers have no
// gap.
func TestCountIsStableAcrossARetriedCommit(t *testing.T) {
	t.Parallel()
	const n = 40
	for _, tries := range []int{-1, 0, 1} {
		t.Run(fmt.Sprintf("tries %d", tries), func(t *testing.T) {
			s := newTestServer(t, "store-hand.jsonnet", Options{VMs: 8})
			if tries >= 0 {
				s.optimisticTries = tries
			}
			var wg sync.WaitGroup
			var mu sync.Mutex
			var got []string
			for range n {
				wg.Go(func() {
					w := doStep(t, s, step{method: "POST", target: "/hits-counted"})
					mu.Lock()
					got = append(got, testutil.CanonicalJSON(t, w.Body.Bytes()))
					mu.Unlock()
				})
			}
			wg.Wait()
			want := make([]string, n)
			for i := range want {
				want[i] = fmt.Sprintf(`{"route":%d}`, i+1)
			}
			sort.Strings(got)
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("numbers = %v, want each of 1..%d once", got, n)
			}
		})
	}
}

// The numbers start again exactly when the store does. A reload that leaves the
// initial store alone keeps them. A reload that changes the initial store
// resets them.
func TestCountAcrossReload(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	write := func(extraRoute, initial string) {
		testutil.WriteFile(t, router, `{
  store:: { things: `+initial+` },
  '/n': { GET(req): { body: req.count.route } },
  `+extraRoute+`
}`)
		testutil.Bump(t, router)
	}
	n := func(s *Server) string {
		w := doStep(t, s, step{method: "GET", target: "/n"})
		return w.Body.String()
	}

	write("", `{}`)
	s := New(Options{Eval: evalOptions(router), Reload: true, ErrOut: &strings.Builder{}})
	if err := s.LoadError(); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		edit func()
		want string
	}{
		{"first", func() {}, "1"},
		{"second", func() {}, "2"},
		{"a route edit keeps counting", func() { write(`'/new': { GET: { body: 1 } },`, `{}`) }, "3"},
		{"an initial store edit starts again", func() { write(`'/new': { GET: { body: 1 } },`, `{ a: { v: 1 } }`) }, "1"},
		{"and counts on from there", func() {}, "2"},
	}
	for _, tt := range tests {
		tt.edit()
		if got := n(s); got != tt.want {
			t.Fatalf("%s: req.count.route = %s, want %s", tt.name, got, tt.want)
		}
	}
}
