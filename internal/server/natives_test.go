package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
)

// session sends n POST /session requests to a fresh server with clock. It
// returns each answer as the Last-Modified header and the body, joined by a
// newline.
func session(t *testing.T, clock eval.Clock, n int) []string {
	t.Helper()
	s := newTestServer(t, "natives.jsonnet", Options{Eval: eval.Options{Clock: clock}})
	var out []string
	for range n {
		w := do(t, s, "POST", "/session", "{}")
		if w.Code != http.StatusCreated {
			t.Fatalf("POST /session = %d: %s", w.Code, w.Body)
		}
		out = append(out, w.Header().Get("Last-Modified")+"\n"+w.Body.String())
	}
	return out
}

type sessionBody struct {
	ID, CreatedAt, Token string
}

func decodeSession(t *testing.T, answer string) sessionBody {
	t.Helper()
	var b sessionBody
	_, body, _ := strings.Cut(answer, "\n")
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatalf("%s: %v", answer, err)
	}
	return b
}

// TestNativesAnswerTheSameBytesUnderAFrozenClock checks that, under the default
// clock, a route that reads time.now(), draws a uuid and signs a token answers
// the same bytes to the same sequence of requests on every server. A clock
// frozen elsewhere moves the timestamps and the token and nothing else. The
// real clock gives up that promise.
func TestNativesAnswerTheSameBytesUnderAFrozenClock(t *testing.T) {
	t.Parallel()
	first := session(t, eval.Clock{}, 3)
	second := session(t, eval.Clock{}, 3)
	for i := range first {
		if first[i] != second[i] {
			t.Errorf("request %d answered differently by two servers:\n%s\n%s", i+1, first[i], second[i])
		}
	}
	if first[0] == first[1] {
		t.Errorf("requests 1 and 2 answered alike; req.count should move the id:\n%s", first[0])
	}
	b := decodeSession(t, first[0])
	if b.CreatedAt != "2025-04-01T12:34:56Z" {
		t.Errorf("createdAt = %s, want the default clock", b.CreatedAt)
	}
	if lm, _, _ := strings.Cut(first[0], "\n"); lm != "Tue, 01 Apr 2025 12:34:56 GMT" {
		t.Errorf("Last-Modified = %q", lm)
	}

	elsewhere := eval.FrozenClock(time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC))
	moved := session(t, elsewhere, 3)
	if again := session(t, elsewhere, 3); again[0] != moved[0] {
		t.Errorf("a clock frozen at one instant answered differently twice:\n%s\n%s", moved[0], again[0])
	}
	m := decodeSession(t, moved[0])
	if m.CreatedAt != "2030-06-01T12:00:00Z" || m.ID != b.ID || m.Token == b.Token {
		t.Errorf("under --clock 2030-06-01T12:00:00Z: %+v; want createdAt moved, the same id, another token than %+v", m, b)
	}

	real1 := decodeSession(t, session(t, eval.RealClock(), 1)[0])
	time.Sleep(2 * time.Millisecond)
	real2 := decodeSession(t, session(t, eval.RealClock(), 1)[0])
	if real1.CreatedAt == real2.CreatedAt || real1.ID != real2.ID {
		t.Errorf("under the real clock: %+v and %+v; want createdAt to advance and the id to stay", real1, real2)
	}
	if at, err := time.Parse(time.RFC3339Nano, real2.CreatedAt); err != nil || time.Since(at) < 0 || time.Since(at) > time.Minute {
		t.Errorf("under the real clock createdAt = %s, want about now", real2.CreatedAt)
	}
}

// TestVerifyReadsTheMocksClock checks that jwt.verify holds exp to the mock's
// clock. A server accepts a token that it issued at the default clock while
// that clock stands. A server whose clock is past the token's exp refuses it
// with the 401 that the route answers, and not a 500.
func TestVerifyReadsTheMocksClock(t *testing.T) {
	t.Parallel()
	token := decodeSession(t, session(t, eval.Clock{}, 1)[0]).Token
	tests := []struct {
		name     string
		clock    eval.Clock
		wantCode int
		wantBody string
	}{
		{"the default clock", eval.Clock{}, 200, `{"sub":"u1"}`},
		{"59 minutes on", eval.FrozenClock(eval.DefaultInstant.Add(59 * time.Minute)), 200, `{"sub":"u1"}`},
		{"an hour on, at exp", eval.FrozenClock(eval.DefaultInstant.Add(time.Hour)), 401,
			`{"error":"expired at 2025-04-01T13:34:56Z; the mock's clock reads 2025-04-01T13:34:56Z"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestServer(t, "natives.jsonnet", Options{Eval: eval.Options{Clock: tt.clock}})
			r := httptest.NewRequest("GET", "/me", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != tt.wantCode || w.Body.String() != tt.wantBody {
				t.Errorf("GET /me = %d %s, want %d %s", w.Code, w.Body, tt.wantCode, tt.wantBody)
			}
		})
	}
}
