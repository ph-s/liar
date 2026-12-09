package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
)

// ownError is one request that liar answers itself, for a client's mistake.
// These are the markers that a router's onError:: shapes. mode is the first
// segment of the path. The function in on-error.jsonnet reads it to choose what
// to do.
type ownError struct {
	marker      marker
	status      int
	method      string
	target      func(mode string) string
	body        string
	contentType string
	opts        Options
}

var ownErrors = []ownError{
	{
		marker: tagBadRequest, status: http.StatusBadRequest, method: "POST",
		target: func(m string) string { return "/" + m + "/multi" }, body: `{not json`, contentType: "application/json",
	},
	{
		marker: tagNotFound, status: http.StatusNotFound, method: "GET",
		target: func(m string) string { return "/" + m + "/ghost" },
	},
	{
		marker: tagMethodNotAllowed, status: http.StatusMethodNotAllowed, method: "DELETE",
		target: func(m string) string { return "/" + m + "/multi" },
	},
	{
		marker: tagTooLarge, status: http.StatusRequestEntityTooLarge, method: "POST",
		target: func(m string) string { return "/" + m + "/multi" }, body: `{"a":"much too long"}`, contentType: "application/json",
		opts: Options{MaxBody: 8},
	},
}

func (e ownError) send(s *Server, mode string) *httptest.ResponseRecorder {
	var body *strings.Reader
	if e.body != "" {
		body = strings.NewReader(e.body)
	}
	var r *http.Request
	if body != nil {
		r = httptest.NewRequest(e.method, e.target(mode), body)
	} else {
		r = httptest.NewRequest(e.method, e.target(mode), nil)
	}
	if e.contentType != "" {
		r.Header.Set("Content-Type", e.contentType)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

// TestOnErrorShapesEachOwnClientError checks what onError:: can change. The
// server serves the function's body and headers. The status, the marker and a
// 405's Allow stay liar's, and a status in the result is ignored. The input to
// the function is liar's error, with what liar's own body carried besides the
// message.
func TestOnErrorShapesEachOwnClientError(t *testing.T) {
	t.Parallel()
	wantInput := map[marker]map[string]any{
		tagBadRequest:       {},
		tagNotFound:         {"nearest": []any{}},
		tagMethodNotAllowed: {"allow": []any{"GET", "HEAD", "POST"}},
		tagTooLarge:         {"limit": float64(8)},
	}
	for _, e := range ownErrors {
		t.Run(string(e.marker), func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, "on-error.jsonnet", e.opts)
			w := e.send(s, "api")
			if w.Code != e.status {
				t.Fatalf("status = %d, want %d: %s", w.Code, e.status, w.Body)
			}
			if got := marker(w.Header().Get(LiarHeader)); got != e.marker {
				t.Errorf("%s = %q, want %q", LiarHeader, got, e.marker)
			}
			if got := w.Header().Get("X-Shape"); got != "api" {
				t.Errorf("X-Shape = %q, want the function's api", got)
			}
			wantAllow := "NOTHING"
			if e.marker == tagMethodNotAllowed {
				wantAllow = "GET, HEAD, POST"
			}
			if got := w.Header().Get("Allow"); got != wantAllow {
				t.Errorf("Allow = %q, want %q", got, wantAllow)
			}
			var got struct {
				Code    string         `json:"code"`
				Message string         `json:"message"`
				Input   map[string]any `json:"input"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("body %s: %v", w.Body, err)
			}
			if got.Code != string(e.marker) {
				t.Errorf("code = %q, want %q", got.Code, e.marker)
			}
			want := map[string]any{
				"marker": string(e.marker), "status": float64(e.status), "message": got.Message,
				"method": e.method, "path": e.target("api"),
			}
			maps.Copy(want, wantInput[e.marker])
			if !jsonEqual(got.Input, want) {
				t.Errorf("input = %v, want %v", got.Input, want)
			}
			var own map[string]any
			_ = json.Unmarshal(e.send(newTestServer(t, "on-error-absent.jsonnet", e.opts), "api").Body.Bytes(), &own)
			if got.Message != own["detail"] {
				t.Errorf("message = %q, want liar's own text, %q", got.Message, own["detail"])
			}
		})
	}
}

// TestOnErrorSamplesMatchTheRealInput checks that the samples a load calls
// onError:: with carry the same fields as the errors the server hands it,
// marker for marker. A function written against one is then written against
// the other.
func TestOnErrorSamplesMatchTheRealInput(t *testing.T) {
	t.Parallel()
	samples := map[string][]string{}
	for _, sample := range loader.OnErrorSamples {
		samples[sample["marker"].(string)] = slices.Sorted(maps.Keys(sample))
	}
	for _, e := range ownErrors {
		s := newTestServer(t, "on-error.jsonnet", e.opts)
		var got struct {
			Input map[string]any `json:"input"`
		}
		if err := json.Unmarshal(e.send(s, "api").Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if keys := slices.Sorted(maps.Keys(got.Input)); !slices.Equal(keys, samples[string(e.marker)]) {
			t.Errorf("%s: the server hands %v, the load's sample %v", e.marker, keys, samples[string(e.marker)])
		}
	}
	if len(samples) != len(ownErrors) {
		t.Errorf("%d samples, want one per marker that takes onError:: (%d)", len(samples), len(ownErrors))
	}
}

// TestOnErrorFailureFallsBackToLiarsOwnBody checks that a function that fails
// is never a second failure. liar answers as if there were no function, byte
// for byte, and -v and the tap say why.
//
// The router loads without a time limit. A route has a limit only in the case
// that is about the limit. Options.Timeout would bound the load as well as the
// routes. A load that the race detector slows past 50ms failed this test for a
// reason the test is not about. Raising the limit would only move that point.
func TestOnErrorFailureFallsBackToLiarsOwnBody(t *testing.T) {
	t.Parallel()
	modes := []struct {
		mode  string
		why   string
		limit time.Duration // what a route may take, set after the load; 0 means no limit
	}{
		{"raise", "onError gave up", 0},
		{"string", "must return an object { body, headers }, got string", 0},
		{"forever", "did not finish within 50ms and was stopped", 50 * time.Millisecond},
		{"no-body", "returned no body", 0},
		{"delay", "liar's own answer has no delay", 0},
		{"marker", `header "Liar" is set by the server`, 0},
	}
	for _, e := range ownErrors {
		for _, m := range modes {
			t.Run(string(e.marker)+"/"+m.mode, func(t *testing.T) {
				t.Parallel()
				opts := e.opts
				opts.Tap = NewTap(4)
				var verbose bytes.Buffer
				opts.Log, opts.ErrOut = LogVerbose, &verbose
				s := newTestServer(t, "on-error.jsonnet", opts)
				absent := newTestServer(t, "on-error-absent.jsonnet", e.opts)
				s.timeout, absent.timeout = m.limit, m.limit

				got, want := e.send(s, m.mode), e.send(absent, m.mode)
				if got.Code != want.Code || got.Body.String() != want.Body.String() || !sameHeaders(got.Header(), want.Header()) {
					t.Fatalf("answered %d %v %s, want liar's own %d %v %s", got.Code, got.Header(), got.Body, want.Code, want.Header(), want.Body)
				}
				entries, _, _ := s.tap.Since(0)
				if len(entries) != 1 || !strings.Contains(entries[0].OnError, m.why) {
					t.Errorf("tap entry onError = %q, want it to say %q", onErrorOf(entries), m.why)
				}
				if !strings.Contains(verbose.String(), "* onError:: failed, so liar answered with its own body:") ||
					!strings.Contains(verbose.String(), m.why) {
					t.Errorf("-v says:\n%s\nwant why onError:: failed: %q", verbose.String(), m.why)
				}
			})
		}
	}
}

// TestOnErrorSuccessIsNotLoggedAsAFailure checks that a good answer leaves
// nothing in the onError field of the tap, and that the std.trace output of the
// function is the trace of the request.
func TestOnErrorSuccessIsNotLoggedAsAFailure(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "on-error.jsonnet", Options{Tap: NewTap(4)})
	w := do(t, s, "GET", "/traced/ghost", "")
	if got := w.Body.String(); got != `{"code":"not-found"}` {
		t.Fatalf("body = %s, want the function's", got)
	}
	entries, _, _ := s.tap.Since(0)
	if len(entries) != 1 || entries[0].OnError != "" || !strings.Contains(entries[0].Trace, "shaping not-found") {
		t.Errorf("tap entry onError %q, trace %q; want no failure and the function's trace", onErrorOf(entries), entries[0].Trace)
	}
	text := do(t, s, "GET", "/text/ghost", "")
	if ct := text.Header().Get("Content-Type"); ct != "text/plain" || text.Body.String() != "no route matches GET /text/ghost" {
		t.Errorf("text answer %q %q, want the message as text/plain", ct, text.Body)
	}
}

// TestOwnClientErrorsWithoutOnErrorAreProblemDetails checks that, without
// onError::, each of the four answers is liar's own Problem Details. The status,
// headers and body match byte for byte.
func TestOwnClientErrorsWithoutOnErrorAreProblemDetails(t *testing.T) {
	t.Parallel()
	want := map[marker]struct {
		header http.Header
		body   string
	}{
		tagBadRequest: {
			http.Header{"Content-Type": {"application/problem+json"}, LiarHeader: {"bad-request"}},
			`{"detail":"request body is not valid JSON: invalid character 'n' looking for beginning of object key string","status":400,"title":"Bad Request","type":"about:blank"}`,
		},
		tagNotFound: {
			http.Header{"Content-Type": {"application/problem+json"}, LiarHeader: {"not-found"}},
			`{"detail":"no route matches GET /api/ghost","nearest":[],"status":404,"title":"Not Found","type":"about:blank"}`,
		},
		tagMethodNotAllowed: {
			http.Header{"Allow": {"GET, HEAD, POST"}, "Content-Type": {"application/problem+json"}, LiarHeader: {"method-not-allowed"}},
			`{"detail":"route /{mode}/multi does not allow DELETE (allowed: GET, HEAD, POST)","status":405,"title":"Method Not Allowed","type":"about:blank"}`,
		},
		tagTooLarge: {
			http.Header{"Content-Type": {"application/problem+json"}, LiarHeader: {"too-large"}},
			`{"detail":"request body exceeds the 8-byte limit","status":413,"title":"Content Too Large","type":"about:blank"}`,
		},
	}
	for _, e := range ownErrors {
		s := newTestServer(t, "on-error-absent.jsonnet", e.opts)
		w := e.send(s, "api")
		if w.Code != e.status || w.Body.String() != want[e.marker].body || !sameHeaders(w.Header(), want[e.marker].header) {
			t.Errorf("%s: %d %v %s\nwant %d %v %s", e.marker, w.Code, w.Header(), w.Body, e.status, want[e.marker].header, want[e.marker].body)
		}
	}
}

// TestOnErrorDoesNotShapeOtherAnswers checks that the markers that do not take
// onError:: answer the same whether or not the router has the function. The
// router may be what failed, and /_liar/ is liar's own API.
func TestOnErrorDoesNotShapeOtherAnswers(t *testing.T) {
	t.Parallel()
	opts := Options{ErrOut: &bytes.Buffer{}}
	with := newRouteTimeoutServer(t, "on-error.jsonnet", opts, 50*time.Millisecond)
	without := newRouteTimeoutServer(t, "on-error-absent.jsonnet", opts, 50*time.Millisecond)
	for _, tt := range []struct {
		name   string
		target string
		tag    marker
	}{
		{"config error", "/boom", tagConfigError},
		{"timeout", "/forever", tagTimeout},
		{"reserved not found", "/_liar/nothing", tagNotFound},
	} {
		got, want := do(t, with, "GET", tt.target, ""), do(t, without, "GET", tt.target, "")
		// Compare the first line alone. The rest of a config error's trace names
		// its own router file.
		first := func(w *httptest.ResponseRecorder) string { return strings.SplitN(w.Body.String(), "\n", 2)[0] }
		if marker(got.Header().Get(LiarHeader)) != tt.tag || got.Code != want.Code || first(got) != first(want) {
			t.Errorf("%s: %d %s %s, want liar's own %d %s", tt.name, got.Code, got.Header().Get(LiarHeader), got.Body, want.Code, want.Body)
		}
	}

	w := httptest.NewRecorder()
	with.failIn(w, httptest.NewRequest("GET", "/api/ghost", nil), with.current(), "", &eval.InternalError{Err: errors.New("kaboom")})
	if marker(w.Header().Get(LiarHeader)) != tagInternalError || !strings.Contains(w.Body.String(), "bug in liar") {
		t.Errorf("internal error: %s %s, want liar's own", w.Header().Get(LiarHeader), w.Body)
	}
}

// TestOwnClientErrorWithoutOnErrorTakesNoVM checks that a router without
// onError:: answers a client's mistake without a VM. With every VM busy, a 404
// is still answered at once.
func TestOwnClientErrorWithoutOnErrorTakesNoVM(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "on-error-absent.jsonnet", Options{VMs: 1})
	g := s.current()
	vm, err := g.pool.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer g.pool.Put(vm)
	if w := do(t, s, "GET", "/api/ghost", ""); w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func onErrorOf(entries []TapEntry) string {
	if len(entries) == 0 {
		return "<no entry>"
	}
	return entries[0].OnError
}

// sameHeaders reports whether two response header sets are equal. It leaves out
// Date, which differs by when each response was written.
func sameHeaders(a, b http.Header) bool {
	a, b = a.Clone(), b.Clone()
	a.Del("Date")
	b.Del("Date")
	return maps.EqualFunc(a, b, slices.Equal)
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
