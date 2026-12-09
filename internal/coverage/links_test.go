package coverage

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/openapi"
	"github.com/ph-s/liar/internal/server"
	"github.com/ph-s/liar/internal/testutil"
)

// serverMock serves a router in process, as liar test does, with the server and its tap.
// cmd/liar holds the one the command uses. This one sends nothing, so it has no Sends.
type serverMock struct {
	srv *server.Server
	tap *server.Tap
}

func newServerMock(t *testing.T, router string) *serverMock {
	t.Helper()
	tap := server.NewTap(1 << 10)
	srv := server.New(server.Options{Eval: eval.Options{RouterPath: router}, Log: server.LogQuiet, ErrOut: io.Discard, Tap: tap})
	if err := srv.LoadError(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.EndWaits)
	return &serverMock{srv: srv, tap: tap}
}

func (m *serverMock) Reset() {
	m.srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/_liar/store", nil))
}

func (m *serverMock) Do(req *http.Request) Answer {
	_, before, _ := m.tap.Since(0)
	m.srv.ServeHTTP(httptest.NewRecorder(), req)
	entries, _, _ := m.tap.Since(before)
	var ans Answer
	for _, e := range entries {
		ans = Answer{ID: e.Seq, Status: e.Status, Header: e.Headers, Body: e.Body, Cut: e.BodyTruncated}
		if e.Matched != nil {
			ans.Method, ans.Pattern = e.Matched.Method, e.Matched.Pattern
		}
	}
	return ans
}

func (m *serverMock) Sends() []Sent { return nil }

// TestLinkIsShownByALaterStepToItsOperation holds how liar test --coverage shows a link of the
// spec, here the one on the 201 of POST /orders that names getOrder. A test shows it when a
// step gets the 201 and a later step goes to GET /orders/{orderId}. Neither a test that stops
// after the create, nor one whose later step goes elsewhere, nor one that reads before it
// creates, shows it.
func TestLinkIsShownByALaterStepToItsOperation(t *testing.T) {
	t.Parallel()
	dir := testutil.Root(t, "testdata/coverage/links")
	data, err := os.ReadFile(filepath.Join(dir, "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	res, err := openapi.Generate(spec, openapi.Options{Source: "openapi.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	files, problems := ReadTests(dir)
	if len(problems) > 0 {
		t.Fatal(problems)
	}

	const link = "ReadOrder"
	tests := []struct {
		name string
		only []string // the tests to run; the link is shown by the first one named, if by any
		want string
	}{
		{"a create, then the read the link names", []string{"an order is created, then read by the link's operation"}, "an order is created, then read by the link's operation"},
		{"a create and nothing after it", []string{"an order is created and nothing reads it back"}, ""},
		{"a create, then another operation", []string{"an order is created, then the list is read"}, ""},
		{"the read before the create", []string{"an order is read, then created"}, ""},
		{"every test of the fixture", nil, "an order is created, then read by the link's operation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var chosen []Named
			for _, f := range files {
				kept := Named{Name: f.Name}
				for _, c := range f.Tests.Tests {
					if tt.only == nil || slices.Contains(tt.only, c.Name) {
						kept.Tests.Tests = append(kept.Tests.Tests, c)
					}
				}
				chosen = append(chosen, kept)
			}
			got := Run(dir, chosen, res.Elements, res.Base, newServerMock(t, filepath.Join(dir, "liar.jsonnet")))
			if len(got.Failed) > 0 {
				t.Fatalf("a step failed: %q", got.Failed)
			}
			for _, o := range got.Elements {
				if o.Kind == openapi.KindLink && o.Name == "201 "+link {
					if o.By != tt.want {
						t.Errorf("%s shown by %q, want %q", o.Name, o.By, tt.want)
					}
					return
				}
			}
			t.Fatalf("no link element named %q in %d elements", link, len(got.Elements))
		})
	}
}
