package server

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
)

// TestConfigErrorHint checks a route that fails at a std member or a native
// that does not exist. The response carries Jsonnet's error alone. At every
// log level, liar's stderr carries that error verbatim, with the hint on the
// line after it. The tap keeps the hint beside the body for the MCP log tool.
func TestConfigErrorHint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		path  string
		level LogLevel
		hint  string
	}{
		{"an unknown std member", "/e", LogSummary, "std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet"},
		{"an unknown native, under -v", "/b", LogVerbose, "std.native('uuid.v4x') is not one of liar's natives, so it is null and calling it fails; nearest: uuid.v4, uuid.v5"},
		{"an unknown std member, under -q", "/e", LogQuiet, "std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			tap := NewTap(TapSize)
			s := newTestServer(t, "../hints/load-router.jsonnet", Options{Log: tt.level, ErrOut: &stderr, Tap: tap})
			w := do(t, s, "GET", tt.path, "")
			if w.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500: %s", w.Code, w.Body.String())
			}
			body := w.Body.String()
			if !strings.HasPrefix(body, "RUNTIME ERROR: ") || strings.Contains(body, eval.HintPrefix) {
				t.Errorf("the 500 body is not Jsonnet's error alone:\n%s", body)
			}
			if want := body + "\n" + eval.HintPrefix + tt.hint + "\n"; !strings.Contains(stderr.String(), want) {
				t.Errorf("stderr does not hold the error then the hint:\n%s\nwant it to contain:\n%s", stderr.String(), want)
			}
			entries, _, _ := tap.Since(0)
			if len(entries) != 1 || entries[0].Hint != tt.hint || entries[0].Body != body {
				t.Errorf("tap entries = %+v, want one with the body and the hint %q", entries, tt.hint)
			}
		})
	}
}
