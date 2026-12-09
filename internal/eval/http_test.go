package eval

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// liar/http.libsonnet answers each case of testdata/http/answer.jsonnet as
// answer.json says. The cases are the route's own response, a declared status
// that Prefer asks for, and a refusal for a parameter or a body that breaks its
// schema. The refusal is tested as declared and with showViolations.
func TestHTTPLibrary(t *testing.T) {
	t.Parallel()
	got, err := vmFor(t, "../http/answer.jsonnet").EvaluateWith(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(testutil.Root(t, "testdata/http/answer.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !testutil.SameJSON(t, string(got), string(want)) {
		t.Errorf("testdata/http/answer.jsonnet evaluates to\n%s\nwant testdata/http/answer.json", testutil.CanonicalJSON(t, got))
	}
}

// http.reject raises its message, and marks the error Rejected only while a
// route answers a request. A failure with the same text that the route did not
// raise through it is not a rejection.
func TestHTTPReject(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "../http/reject.jsonnet")
	for _, tt := range []struct {
		pattern  string
		rejected bool
		head     string
	}{
		{"/reject", true, "RUNTIME ERROR: qty: must be positive\n"},
		{"/assert-reject", true, "RUNTIME ERROR: qty: must be positive\n"},
		{"/assert", false, "RUNTIME ERROR: qty: must be positive\n"},
		{"/error", false, "RUNTIME ERROR: qty: must be positive\n"},
		{"/not-a-string", false, "RUNTIME ERROR: std.native('http.reject'): message must be a string, got number\n"},
		{"/two-arguments", false, "RUNTIME ERROR: "},
	} {
		_, err := v.EvaluateRoute(context.Background(), Call{Pattern: tt.pattern, Method: "GET", Req: Request{Method: "GET"}})
		e, ok := errors.AsType[*Error](err)
		if !ok {
			t.Errorf("%s: %v, want an *Error", tt.pattern, err)
			continue
		}
		if e.Rejected != tt.rejected || Rejected(err) != tt.rejected || !strings.HasPrefix(e.Msg, tt.head) {
			t.Errorf("%s: Rejected %v, %q; want %v, starting %q", tt.pattern, e.Rejected, e.Msg, tt.rejected, tt.head)
		}
		if tt.rejected && e.Hint != "" {
			t.Errorf("%s: hint %q, want none for a rejection", tt.pattern, e.Hint)
		}
	}

	_, err := vmFor(t, "../http/reject-eval.jsonnet").EvaluateWith(context.Background(), nil)
	if e, ok := errors.AsType[*Error](err); !ok || e.Rejected || !strings.HasPrefix(e.Msg, "RUNTIME ERROR: no request\n") {
		t.Errorf("outside a route: %v, want an *Error that is not Rejected", err)
	}
}
