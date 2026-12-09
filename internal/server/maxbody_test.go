package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestMaxBodyCases checks that a body over the limit gets a 413 Problem Details
// document. A malformed body gets a 400 instead, which is a different error
// from a body that is only too big.
func TestMaxBodyCases(t *testing.T) {
	t.Parallel()
	const small = `{"n":1}` // 7 bytes

	tests := []struct {
		name       string
		maxBody    int64
		body       string
		wantStatus int
	}{
		{"under the limit", 64, small, http.StatusCreated},
		{"exactly at the limit", int64(len(small)), small, http.StatusCreated},
		{"one byte over the limit", int64(len(small)) - 1, small, http.StatusRequestEntityTooLarge},
		{"unlimited by default", 0, `{"big":"` + strings.Repeat("a", 1<<20) + `"}`, http.StatusCreated},
		{"oversize wins over malformed", 4, `{not valid`, http.StatusRequestEntityTooLarge},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestServer(t, "envelope.jsonnet", Options{MaxBody: tt.maxBody})
			r := httptest.NewRequest("POST", "/multi", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantStatus, w.Body.String())
			}
			if tt.wantStatus == http.StatusRequestEntityTooLarge {
				if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
					t.Fatalf("Content-Type = %q, want application/problem+json", ct)
				}
				if !strings.Contains(w.Body.String(), `"title":"Content Too Large"`) {
					t.Fatalf("413 body = %q, want a Problem Details object", w.Body.String())
				}
			}
		})
	}
}
