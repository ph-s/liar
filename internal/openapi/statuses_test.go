package openapi

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// statusFixtures lists every fixture that an import is served from: the golden ones and the
// stateful ones.
var statusFixtures = func() []string {
	set := map[string]bool{"references": true}
	for _, f := range statefulFixtures {
		set[f] = true
	}
	return slices.Sorted(maps.Keys(set))
}()

// TestImportedStatusesUnchanged sends every operation of each fixture's import the same
// requests in the same order. It holds the stateful run to statuses.txt, and the stateless
// run to statuses-stateless.txt where that file exists and to statuses.txt where it does not,
// so a fixture whose two runs agree keeps one golden. The requests are a request as the walk
// makes it, each declared status asked for with Prefer, and one undeclared status. They also
// include the request without its query and headers, each parameter with a value that its
// schema refuses, and a body that is not the object it should be. What an import writes may
// change shape. What a client gets from it may not, unless the change is meant and read. Run
// with -update to accept a change, then read the diff: statuses-stateless.txt is written only
// when the stateless output differs from statuses.txt, and one that no longer differs is
// removed.
func TestImportedStatusesUnchanged(t *testing.T) {
	t.Parallel()
	for _, fixture := range statusFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, fixture)))
			if err != nil {
				t.Fatal(err)
			}
			run := func(stateless bool) string {
				s, _, err := serveSpec(parseFixture(t, rel), Options{Stateless: stateless}, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				return strings.Join(statuses(t, s), "\n") + "\n"
			}
			dir := filepath.Join(fixtures, fixture)
			statefulPath, statelessPath := filepath.Join(dir, "statuses.txt"), filepath.Join(dir, "statuses-stateless.txt")

			stateful := run(false)
			if *update {
				if err := os.WriteFile(statefulPath, []byte(stateful), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(statefulPath)
			if err != nil {
				t.Fatal(err)
			}
			if stateful != string(want) {
				t.Errorf("statuses differ from %s (run go test -update and read the diff):\n%s", statefulPath, stateful)
			}

			// A subtest of the stateful run, not a sibling: under -update it needs the
			// statuses.txt that the stateful run has just written.
			t.Run("stateless", func(t *testing.T) {
				got := run(true)
				if *update {
					if got == stateful {
						if err := os.Remove(statelessPath); err != nil && !os.IsNotExist(err) {
							t.Fatal(err)
						}
					} else if err := os.WriteFile(statelessPath, []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				path := statelessPath
				want, err := os.ReadFile(path)
				if os.IsNotExist(err) {
					path = statefulPath
					want, err = os.ReadFile(path)
				}
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Errorf("stateless statuses differ from %s (run go test -update and read the diff):\n%s", path, got)
				}
			})
		})
	}
}

// statuses sends the requests that TestImportedStatusesUnchanged holds, reads before writes
// as neverWorse orders them. It returns a line for each request: method, target, what was
// varied, status.
func statuses(t *testing.T, s *served) []string {
	t.Helper()
	type call struct {
		e      pathEntry
		method string
	}
	var reads, writes []call
	for _, e := range s.servedEntries() {
		for _, method := range methodOrder {
			if obj(e.item[method]) == nil || method == "head" || method == "options" || method == "trace" {
				continue
			}
			if method == "get" {
				reads = append(reads, call{e, method})
			} else {
				writes = append(writes, call{e, method})
			}
		}
	}
	var lines []string
	send := func(method, target, what string, body any, headers map[string]string) {
		ans := s.do(method, target, body, headers)
		lines = append(lines, fmt.Sprintf("%s %s %s: %d", method, target, what, ans.status))
	}
	for _, c := range append(reads, writes...) {
		op := obj(c.e.item[c.method])
		method := strings.ToUpper(c.method)
		req, err := s.request(c.e, op, nil)
		if err != nil {
			lines = append(lines, fmt.Sprintf("%s %s: no request: %v", method, c.e.path, err))
			continue
		}
		send(method, req.target, "as walked", req.body, req.headers)
		declared := slices.Sorted(maps.Keys(obj(op["responses"])))
		for _, code := range append(declared, "418") {
			if code == "default" || strings.ContainsAny(code, "Xx") {
				continue
			}
			send(method, req.target, "Prefer: code="+code, req.body, plusHeader(req.headers, "Prefer", "code="+code))
		}
		if bare, _, _ := strings.Cut(req.target, "?"); bare != req.target || len(req.headers) > 0 {
			send(method, bare, "no query or headers", req.body, nil)
		}
		params, err := s.a.parameters(c.e.item, op)
		if err != nil {
			t.Fatal(err)
		}
		for _, prm := range params {
			bad, ok := refused(obj(s.a.resolved(prm["schema"])))
			if !ok {
				continue
			}
			name := str(prm["name"])
			switch str(prm["in"]) {
			case "path":
				r, err := s.request(c.e, op, map[string]string{paramName(name): bad})
				if err != nil {
					t.Fatal(err)
				}
				send(method, r.target, "bad path "+name, r.body, r.headers)
			case "query":
				send(method, withQuery(req.target, name, bad), "bad query "+name, req.body, req.headers)
			case "header":
				send(method, req.target, "bad header "+name, req.body, plusHeader(req.headers, name, bad))
			}
		}
		if req.body != nil {
			send(method, req.target, "body []", []any{}, req.headers)
		}
	}
	return lines
}

// refused returns a value of a parameter's string that its schema refuses, where one is easy
// to name. Examples are a word for a number or a boolean, and a value outside an enum.
func refused(schema map[string]any) (string, bool) {
	if len(asList(schema["enum"])) > 0 {
		return "not-in-the-enum", true
	}
	switch schemaType(schema) {
	case "integer", "number", "boolean":
		return "abc", true
	}
	return "", false
}

func plusHeader(headers map[string]string, name, value string) map[string]string {
	out := maps.Clone(headers)
	if out == nil {
		out = map[string]string{}
	}
	out[name] = value
	return out
}

func withQuery(target, name, value string) string {
	path, raw, _ := strings.Cut(target, "?")
	q, _ := url.ParseQuery(raw)
	q.Set(name, value)
	return path + "?" + q.Encode()
}
