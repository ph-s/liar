package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// Liar marks every response that liar generates itself, and no response that a
// route produces. So a faked backend failure stays byte-faithful and can still
// be told apart from the real one.

func TestServerErrorsCarryTheMarker(t *testing.T) {
	tests := []struct {
		name       string
		router     string
		opts       Options
		method     string
		target     string
		body       string
		wantStatus int
		wantTag    marker
	}{
		{"not found", "envelope.jsonnet", Options{}, "GET", "/ghost", "", http.StatusNotFound, tagNotFound},
		{"method not allowed", "envelope.jsonnet", Options{}, "DELETE", "/multi", "", http.StatusMethodNotAllowed, tagMethodNotAllowed},
		{"body too large", "envelope.jsonnet", Options{MaxBody: 8}, "POST", "/echo/1", `{"a":"much too long"}`, http.StatusRequestEntityTooLarge, tagTooLarge},
		{"config error", "envelope.jsonnet", Options{}, "GET", "/boom", "", http.StatusInternalServerError, tagConfigError},
		{
			"timeout", "rails.jsonnet",
			Options{VMs: 1, Timeout: 30 * time.Millisecond, ErrOut: io.Discard},
			"GET", "/slow", "", http.StatusGatewayTimeout, tagTimeout,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newRouteTimeoutServer(t, tt.router, tt.opts, tt.opts.Timeout)
			w := do(t, s, tt.method, tt.target, tt.body)
			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantStatus, w.Body.String())
			}
			if got := marker(w.Header().Get(LiarHeader)); got != tt.wantTag {
				t.Fatalf("%s = %q, want %q", LiarHeader, got, tt.wantTag)
			}
		})
	}
}

func TestBadRequestBodyCarriesTheMarker(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	r := httptest.NewRequest("POST", "/multi", strings.NewReader(`{not valid`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
	if got := marker(w.Header().Get(LiarHeader)); got != tagBadRequest {
		t.Fatalf("%s = %q, want %q", LiarHeader, got, tagBadRequest)
	}
}

func TestRouteProducedResponseHasNoMarker(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "envelope.jsonnet", Options{})

	// A route can return any status the envelope allows, including a 500. None
	// of these is liar's own, so none carries Liar.
	for _, target := range []string{"/static", "/status", "/no-content"} {
		w := do(t, s, "GET", target, "")
		if got := w.Header().Get(LiarHeader); got != "" {
			t.Fatalf("%s %s = %q, want empty: the response came from the liar file", LiarHeader, target, got)
		}
	}
}

// TestFakedErrorsAreDistinguishableByTheMarkerAlone checks that a mock of a
// failing backend is byte-identical to liar's own error of the same status.
// The Liar header is the only difference.
func TestFakedErrorsAreDistinguishableByTheMarkerAlone(t *testing.T) {
	t.Parallel()
	own := newTestServer(t, "envelope.jsonnet", Options{})
	fake := newTestServer(t, "mimic.jsonnet", Options{})

	t.Run("404", func(t *testing.T) {
		r := do(t, own, "GET", "/ghost", "")
		f := do(t, fake, "GET", "/fake-not-found", "")
		if r.Code != f.Code || r.Code != http.StatusNotFound {
			t.Fatalf("status: own %d, fake %d, want both 404", r.Code, f.Code)
		}
		if r.Header().Get("Content-Type") != f.Header().Get("Content-Type") {
			t.Fatalf("Content-Type: own %q, fake %q", r.Header().Get("Content-Type"), f.Header().Get("Content-Type"))
		}
		if testutil.CanonicalJSON(t, r.Body.Bytes()) != testutil.CanonicalJSON(t, f.Body.Bytes()) {
			t.Fatalf("bodies differ:\n own %s\n fake %s", r.Body, f.Body)
		}
		if r.Header().Get(LiarHeader) != string(tagNotFound) || f.Header().Get(LiarHeader) != "" {
			t.Fatalf("marker: own %q (want %q), fake %q (want empty)",
				r.Header().Get(LiarHeader), tagNotFound, f.Header().Get(LiarHeader))
		}
	})

	t.Run("text/plain 500", func(t *testing.T) {
		r := do(t, own, "GET", "/boom", "")
		f := do(t, fake, "GET", "/fake-config-error", "")
		if r.Code != f.Code || r.Code != http.StatusInternalServerError {
			t.Fatalf("status: own %d, fake %d, want both 500", r.Code, f.Code)
		}
		for who, ct := range map[string]string{"own": r.Header().Get("Content-Type"), "fake": f.Header().Get("Content-Type")} {
			if ct != "text/plain; charset=utf-8" {
				t.Fatalf("%s Content-Type = %q, want text/plain; charset=utf-8", who, ct)
			}
		}
		if !strings.HasPrefix(r.Body.String(), "RUNTIME ERROR:") || !strings.HasPrefix(f.Body.String(), "RUNTIME ERROR:") {
			t.Fatalf("body prefixes: own %q, fake %q", r.Body.String(), f.Body.String())
		}
		if r.Header().Get(LiarHeader) != string(tagConfigError) || f.Header().Get(LiarHeader) != "" {
			t.Fatalf("marker: own %q, fake %q", r.Header().Get(LiarHeader), f.Header().Get(LiarHeader))
		}
	})
}

// TestRouteDeclaringMarkerIsAConfigError checks that a route that declares
// Liar, in any case, is a config error. The error names the header as the
// route spelled it, as it already does for a declared Content-Length.
func TestRouteDeclaringMarkerIsAConfigError(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "mimic.jsonnet", Options{})
	for _, tt := range []struct{ path, want string }{
		{"/declares-marker", `header "Liar" is set by the server`},
		{"/declares-marker-lowercase", `header "liar" is set by the server`},
	} {
		w := do(t, s, "GET", tt.path, "")
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("%s: status = %d, want 500: %s", tt.path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), tt.want) {
			t.Fatalf("%s: body = %q, want it to contain %q", tt.path, w.Body.String(), tt.want)
		}
	}
}
