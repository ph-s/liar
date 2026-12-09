package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// verboseBlocks splits the ErrOut buffer into one string per request block.
// Each block starts with the '*' opener line. It is the only '*' line that is
// followed immediately by an HTTP method. The trace and the truncation notes
// are '*' lines too, but a method never follows them.
func verboseBlocks(t *testing.T, out string) []string {
	t.Helper()
	var blocks []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			blocks = append(blocks, cur.String())
			cur.Reset()
		}
	}
	for line := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		if isSummaryLine(line) {
			flush()
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
	}
	flush()
	return blocks
}

func isSummaryLine(line string) bool {
	rest, ok := strings.CutPrefix(line, "* ")
	if !ok {
		return false
	}
	for _, m := range []string{"GET ", "POST ", "PUT ", "DELETE ", "HEAD ", "OPTIONS "} {
		if strings.HasPrefix(rest, m) {
			return true
		}
	}
	return false
}

func TestVerboseBlockFor200(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newTestServer(t, "verbose.jsonnet", Options{Log: LogVerbose, ErrOut: &buf})

	r := httptest.NewRequest("POST", "/echo", strings.NewReader(`{"n":42}`))
	r.Header.Set("Content-Type", "application/json")
	s.ServeHTTP(httptest.NewRecorder(), r)

	block := buf.String()
	for _, want := range []string{
		"* POST /echo 200",
		"< POST /echo HTTP/1.1",
		"< Content-Type: application/json",
		"< Host: ",
		// The bare separator line comes first. Then the body follows, raw and
		// without a prefix, as in curl -v itself. So the body can be piped
		// straight into jq.
		"<\n{\"n\":42}\n",
		"> HTTP/1.1 200 OK",
		"> Content-Type: application/json",
		">\n{\"n\":42}\n",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("verbose block missing %q:\n%s", want, block)
		}
	}
}

// TestVerboseShowsAnUnroutedBody checks that a request that no route ran for
// still shows the body it sent. A mistyped path or method is the case where
// the caller most wants to see what went out.
func TestVerboseShowsAnUnroutedBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		method string
		target string
		opener string
	}{
		{"a 404", "POST", "/nope", "* POST /nope 404"},
		{"a 405", "PUT", "/echo", "* PUT /echo 405"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			s := newTestServer(t, "verbose.jsonnet", Options{Log: LogVerbose, ErrOut: &buf})
			r := httptest.NewRequest(tt.method, tt.target, strings.NewReader(`{"sent":true}`))
			r.Header.Set("Content-Type", "application/json")
			s.ServeHTTP(httptest.NewRecorder(), r)

			block := buf.String()
			if !strings.HasPrefix(block, tt.opener) {
				t.Fatalf("want a block opening %q:\n%s", tt.opener, block)
			}
			if !strings.Contains(block, "<\n{\"sent\":true}\n") || strings.Contains(block, "not read") {
				t.Fatalf("want the request body after the separator, and no not-read note:\n%s", block)
			}
		})
	}
}

// TestVerboseShowsTheBodyLiarAnswers checks that a CORS preflight and a router
// that does not load read the body too, as a 404 and a 405 do. So -v shows what
// was sent, whoever answered the request.
func TestVerboseShowsTheBodyLiarAnswers(t *testing.T) {
	t.Parallel()
	preflight := httptest.NewRequest("OPTIONS", "/ok", strings.NewReader(`{"sent":true}`))
	preflight.Header.Set("Origin", "http://localhost:3000")
	preflight.Header.Set("Access-Control-Request-Method", "GET")
	tests := []struct {
		name   string
		router string
		opts   Options
		r      *http.Request
		marker string
	}{
		{"a CORS preflight", "verbose.jsonnet", Options{CORS: true}, preflight, "[liar:preflight]"},
		{"a router that does not load", "malformed.jsonnet", Options{},
			httptest.NewRequest("POST", "/broken", strings.NewReader(`{"sent":true}`)), "[liar:config-error]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			tt.opts.Log, tt.opts.ErrOut = LogVerbose, &buf
			tt.opts.Eval.RouterPath = fixtureDir + tt.router
			New(tt.opts).ServeHTTP(httptest.NewRecorder(), tt.r)

			var block string
			for _, b := range verboseBlocks(t, buf.String()) {
				if isSummaryLine(strings.SplitN(b, "\n", 2)[0]) {
					block = b
				}
			}
			opener, _, _ := strings.Cut(block, "\n")
			if !strings.HasSuffix(opener, tt.marker) {
				t.Fatalf("want an opener ending %s:\n%s", tt.marker, buf.String())
			}
			if !strings.Contains(block, "<\n{\"sent\":true}\n") || strings.Contains(block, "not read") {
				t.Fatalf("want the request body after the separator, and no not-read note:\n%s", block)
			}
		})
	}
}

// TestVerboseMarksABodyPastTheLimit checks that a body past MaxBody is shown up
// to the limit. -v says that the rest was not read. It does not claim a size
// that it never counted.
func TestVerboseMarksABodyPastTheLimit(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newTestServer(t, "verbose.jsonnet", Options{Log: LogVerbose, ErrOut: &buf, MaxBody: 10})
	r := httptest.NewRequest("POST", "/echo", strings.NewReader(strings.Repeat("x", 100)))
	r.Header.Set("Content-Type", "text/plain")
	s.ServeHTTP(httptest.NewRecorder(), r)
	want := "<\nxxxxxxxxxx\n* request body truncated: 10 bytes shown of more than 10; the rest was not read\n> HTTP/1.1 413"
	if !strings.Contains(buf.String(), want) {
		t.Fatalf("want %q in:\n%s", want, buf.String())
	}
}

// TestVerboseBlockForVerbatim500 holds -v, the CLI half of the MCP log tool, to
// the marker of each 500 that carries Jsonnet's text. TestTapRecordsEveryOutcome
// holds the tap to the same routes.
func TestVerboseBlockForVerbatim500(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		target string
		want   []string
	}{
		{"/boom", []string{"* GET /boom 500", "[liar:config-error]", "> Liar: config-error", "RUNTIME ERROR: kaboom"}},
		{"/reject", []string{"* GET /reject 500", "[liar:rejected]", "> Liar: rejected", "RUNTIME ERROR: no thanks"}},
	} {
		t.Run(tt.target, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			s := newTestServer(t, "verbose.jsonnet", Options{Log: LogVerbose, ErrOut: &buf})

			do(t, s, "GET", tt.target, "")

			block := buf.String()
			for _, want := range tt.want {
				if !strings.Contains(block, want) {
					t.Fatalf("verbose block for a verbatim 500 missing %q:\n%s", want, block)
				}
			}
		})
	}
}

func TestVerboseCapturesTrace(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newTestServer(t, "verbose.jsonnet", Options{Log: LogVerbose, ErrOut: &buf})

	do(t, s, "GET", "/trace", "")

	block := buf.String()
	if !strings.Contains(block, "* trace:") || !strings.Contains(block, "handled GET /trace") {
		t.Fatalf("verbose block missing the captured std.trace output:\n%s", block)
	}
}

func TestVerboseTruncatesLargeBodies(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newTestServer(t, "verbose.jsonnet", Options{Log: LogVerbose, ErrOut: &buf})

	w := do(t, s, "GET", "/big", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}

	block := buf.String()
	// The real body is about 5 KiB. The block shows 4096 bytes and names the
	// rest.
	if !strings.Contains(block, "* response body truncated: 4096 bytes shown,") || !strings.Contains(block, "more not shown") {
		t.Fatalf("want a truncation notice with a dropped-byte count:\n%s", block)
	}
}

// TestVerbose504ShowsTheTraceWrittenBeforeTheKill checks that a 504 shows the
// trace. Evaluation is synchronous, so when a 504 is recorded, nothing is
// still writing to the trace buffer. Whatever std.trace wrote before the
// interrupt fired is in the buffer.
func TestVerbose504ShowsTheTraceWrittenBeforeTheKill(t *testing.T) {
	var buf bytes.Buffer
	s := newRouteTimeoutServer(t, "rails.jsonnet", Options{Log: LogVerbose, VMs: 2, ErrOut: &buf}, 15*time.Millisecond)

	w := do(t, s, "GET", "/slow-trace", "")
	if w.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", w.Code)
	}

	// Keep only the verbose block, because logf also writes the "exceeded ...
	// and was stopped" warning.
	var block string
	for _, b := range verboseBlocks(t, buf.String()) {
		if strings.HasPrefix(b, "* GET /slow-trace ") {
			block = b
		}
	}
	if !strings.Contains(block, "* trace:") || !strings.Contains(block, "started /slow-trace") {
		t.Fatalf("504 block should show the trace written before the timeout stopped the evaluation:\n%s", block)
	}
}

// TestVerboseBlocksDoNotInterleave checks that with the pool at GOMAXPROCS and
// concurrent requests, every -v block arrives whole. It is meaningful under
// -race.
func TestVerboseBlocksDoNotInterleave(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	var mu sync.Mutex
	s := newTestServer(t, "verbose.jsonnet", Options{Log: LogVerbose, ErrOut: &lockedWriter{w: &buf, mu: &mu}})

	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("POST", "/echo", strings.NewReader(`{"k":"vvvvvvvvvv"}`)))
			if w.Code != http.StatusOK {
				t.Errorf("status = %d", w.Code)
			}
		})
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	blocks := verboseBlocks(t, buf.String())
	if len(blocks) != 40 {
		t.Fatalf("got %d blocks, want 40: a wrong count means two blocks merged", len(blocks))
	}
	for _, b := range blocks {
		// A whole block has exactly one summary line and its own request body
		// line. An interleaved block would have a second summary in the middle.
		if n := strings.Count(b, "* POST /echo 200"); n != 1 {
			t.Fatalf("block has %d summary lines, want 1 (interleaved):\n%s", n, b)
		}
		if !strings.Contains(b, `{"k":"vvvvvvvvvv"}`) {
			t.Fatalf("block missing its own body:\n%s", b)
		}
	}
}

// lockedWriter serializes Write, so that the bytes.Buffer of the test is safe
// under concurrent requests. It does not borrow the lock of the server.
type lockedWriter struct {
	w  *bytes.Buffer
	mu *sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
