package eval

import (
	"context"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

func TestNewMissingRouterFile(t *testing.T) {
	t.Parallel()
	_, err := New(Options{RouterPath: testdataDir + "does-not-exist.jsonnet"})
	if err == nil {
		t.Fatal("New() succeeded, want error")
	}
	if !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("New() error = %q, want it to name the missing file plainly", err.Error())
	}
}

func TestNewExtVars(t *testing.T) {
	t.Parallel()
	v, err := New(Options{
		RouterPath: testdataDir + "extvar.jsonnet",
		ExtVars:    map[string]string{"env": "production"},
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	got, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/config", Method: "GET", Req: Request{Method: "GET"}})
	if err != nil {
		t.Fatalf("EvaluateRoute(): %v", err)
	}
	want := `{"body":{"env":"production"}}`
	if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(want)) {
		t.Fatalf("EvaluateRoute() = %s, want %s", got, want)
	}
}

func TestNewExtCodes(t *testing.T) {
	t.Parallel()
	v, err := New(Options{
		RouterPath: testdataDir + "extcode.jsonnet",
		// A whole object, which is the shape that --var-file produces. The
		// router reads a nested field, so a string cannot stand in for it.
		ExtCodes: map[string]string{"config": "{ flags: { debug: true } }"},
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	got, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/config", Method: "GET", Req: Request{Method: "GET"}})
	if err != nil {
		t.Fatalf("EvaluateRoute(): %v", err)
	}
	want := `{"body":{"debug":true}}`
	if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(want)) {
		t.Fatalf("EvaluateRoute() = %s, want %s", got, want)
	}
}

// TestNewExtCodeFileErrorIsVerbatim checks that an error inside a file bound
// through the --var-file desugaring keeps its own path, its line and the
// <extvar:name> frame. This is why the flag builds an `import` expression and
// does not read the file in Go.
func TestNewExtCodeFileErrorIsVerbatim(t *testing.T) {
	t.Parallel()
	v, err := New(Options{
		RouterPath: testdataDir + "extcode.jsonnet",
		ExtCodes:   map[string]string{"config": "import @'" + testutil.Root(t, "testdata/extconfig/broken.jsonnet") + "'"},
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	_, err = v.EvaluateRoute(context.Background(), Call{Pattern: "/config", Method: "GET", Req: Request{Method: "GET"}})
	if err == nil {
		t.Fatal("EvaluateRoute() succeeded, want the broken config's error")
	}
	got := errText(err)
	for _, want := range []string{
		"testdata/extconfig/broken.jsonnet:3:19-38",
		"Unknown variable: nonexistent_setting",
		"<extvar:config>",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("EvaluateRoute() error = %q, want substring %q", got, want)
		}
	}
}
