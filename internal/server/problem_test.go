package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// TestOwnErrorsAreProblemDetails checks that each marker that liar answers with
// a JSON body is application/problem+json with RFC 9457's members. The two 500s
// stay the plain text that Jsonnet wrote.
func TestOwnErrorsAreProblemDetails(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		marker  marker
		status  int
		title   string
		extra   []string // members beyond type, title, status and detail
		allow   string
		request func(t *testing.T) *httptest.ResponseRecorder
	}{
		{name: "bad request", marker: tagBadRequest, status: 400, title: "Bad Request",
			request: func(t *testing.T) *httptest.ResponseRecorder {
				t.Helper()
				return ownErrors[0].send(newTestServer(t, "on-error-absent.jsonnet", Options{}), "api")
			}},
		{name: "not found", marker: tagNotFound, status: 404, title: "Not Found", extra: []string{"nearest"},
			request: func(t *testing.T) *httptest.ResponseRecorder {
				t.Helper()
				return do(t, newTestServer(t, "envelope.jsonnet", Options{}), "GET", "/ghost", "")
			}},
		{name: "method not allowed", marker: tagMethodNotAllowed, status: 405, title: "Method Not Allowed", allow: "GET, HEAD, POST",
			request: func(t *testing.T) *httptest.ResponseRecorder {
				t.Helper()
				return do(t, newTestServer(t, "envelope.jsonnet", Options{}), "DELETE", "/multi", "")
			}},
		{name: "too large", marker: tagTooLarge, status: 413, title: "Content Too Large",
			request: func(t *testing.T) *httptest.ResponseRecorder {
				t.Helper()
				return ownErrors[3].send(newTestServer(t, "on-error-absent.jsonnet", ownErrors[3].opts), "api")
			}},
		{name: "bad gateway", marker: tagBadGateway, status: 502, title: "Bad Gateway",
			request: func(t *testing.T) *httptest.ResponseRecorder {
				t.Helper()
				return do(t, newProxyServer(t, "http://127.0.0.1:1", Options{}), "GET", "/down", "")
			}},
		{name: "timeout", marker: tagTimeout, status: 504, title: "Gateway Timeout",
			request: func(t *testing.T) *httptest.ResponseRecorder {
				t.Helper()
				return do(t, newRouteTimeoutServer(t, "rails.jsonnet", Options{VMs: 2, ErrOut: io.Discard}, 20*time.Millisecond), "GET", "/slow", "")
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := tt.request(t)
			if w.Code != tt.status || marker(w.Header().Get(LiarHeader)) != tt.marker {
				t.Fatalf("%d %s, want %d %s: %s", w.Code, w.Header().Get(LiarHeader), tt.status, tt.marker, w.Body)
			}
			if got := w.Header().Get("Content-Type"); got != "application/problem+json" {
				t.Errorf("Content-Type = %q, want application/problem+json", got)
			}
			if tt.allow != "" && w.Header().Get("Allow") != tt.allow {
				t.Errorf("Allow = %q, want %q", w.Header().Get("Allow"), tt.allow)
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %s: %v", w.Body, err)
			}
			if len(body) != 4+len(tt.extra) {
				t.Errorf("members of %v, want type, title, status, detail and %v", body, tt.extra)
			}
			for _, k := range tt.extra {
				if _, ok := body[k]; !ok {
					t.Errorf("no %q in %v", k, body)
				}
			}
			if body["type"] != "about:blank" || body["title"] != tt.title || body["status"] != float64(tt.status) {
				t.Errorf("body %v, want type about:blank, title %q, status %d", body, tt.title, tt.status)
			}
			if d, ok := body["detail"].(string); !ok || d == "" {
				t.Errorf("body %v has no detail", body)
			}
		})
	}
}

// TestConfigErrorStaysPlainText checks that Jsonnet's error is passed through
// as it is, so the two 500s are plain text.
func TestConfigErrorStaysPlainText(t *testing.T) {
	t.Parallel()
	w := do(t, newTestServer(t, "mimic.jsonnet", Options{}), "GET", "/fake-config-error", "")
	if got := w.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", got)
	}
	r := httptest.NewRecorder()
	s := newTestServer(t, "envelope.jsonnet", Options{})
	s.failIn(r, httptest.NewRequest("GET", "/x", nil), s.current(), "", &eval.InternalError{Err: io.EOF})
	if got := r.Header().Get("Content-Type"); r.Code != 500 || got != "text/plain; charset=utf-8" {
		t.Errorf("internal error: %d %q, want 500 text/plain; charset=utf-8", r.Code, got)
	}
}

// TestProblemTitlesMatchTheHelpers checks that the titles liar writes for its
// own answers are the ones that the helpers in liar/errors.libsonnet write for
// the same status.
func TestProblemTitlesMatchTheHelpers(t *testing.T) {
	t.Parallel()
	var calls []string
	for status := range problemTitles {
		calls = append(calls, `"`+strconv.Itoa(status)+`": e.response(`+strconv.Itoa(status)+`, 'x').body.title`)
	}
	path := t.TempDir() + "/titles.jsonnet"
	testutil.WriteFile(t, path, "local e = import 'liar/errors.libsonnet';\n{\n"+strings.Join(calls, ",\n")+"\n}")
	v, err := eval.New(eval.Options{RouterPath: path})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := v.EvaluateWith(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	for status, title := range problemTitles {
		if got[strconv.Itoa(status)] != title {
			t.Errorf("status %d: the helpers say %q, liar's own answer says %q", status, got[strconv.Itoa(status)], title)
		}
	}
}
