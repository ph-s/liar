package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
)

// seqs returns the Seq of each entry, in order.
func seqs(entries []TapEntry) []uint64 {
	out := make([]uint64, len(entries))
	for i, e := range entries {
		out[i] = e.Seq
	}
	return out
}

// tapOf fires n entries through a tap of the given size. The Path of each entry
// is its own ordinal, so a test can tell which requests survived.
func tapOf(size, n int) *Tap {
	tap := NewTap(size)
	for i := 1; i <= n; i++ {
		tap.record(TapEntry{Path: "/" + strconv.Itoa(i)}, 0)
	}
	return tap
}

// TestTapRetention checks that the ring holds the newest N entries and no more,
// in order, however many were fired.
func TestTapRetention(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		size      int
		fired     int
		wantSeqs  []uint64
		wantFirst string // the Path of the oldest entry held
	}{
		{"nothing fired", 3, 0, nil, ""},
		{"fewer than N", 3, 2, []uint64{1, 2}, "/1"},
		{"exactly N", 3, 3, []uint64{1, 2, 3}, "/1"},
		{"N plus one drops the oldest", 3, 4, []uint64{2, 3, 4}, "/2"},
		{"N plus k keeps the newest N", 3, 10, []uint64{8, 9, 10}, "/8"},
		{"a size of one holds the latest", 1, 5, []uint64{5}, "/5"},
		{"the real size", TapSize, TapSize + 37, nil, "/38"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tap := tapOf(tt.size, tt.fired)
			entries, cursor, _ := tap.Since(0)

			if cursor != uint64(tt.fired) { //nolint:gosec // a small count from the table
				t.Errorf("cursor = %d, want %d: the highest Seq assigned, held or not", cursor, tt.fired)
			}
			if want := min(tt.size, tt.fired); len(entries) != want {
				t.Fatalf("held %d entries, want %d", len(entries), want)
			}
			if tt.wantSeqs != nil && !slices.Equal(seqs(entries), tt.wantSeqs) {
				t.Errorf("seqs = %v, want %v", seqs(entries), tt.wantSeqs)
			}
			for i := 1; i < len(entries); i++ {
				if entries[i].Seq != entries[i-1].Seq+1 {
					t.Fatalf("seqs %d then %d: not consecutive, so not in order", entries[i-1].Seq, entries[i].Seq)
				}
			}
			if tt.wantFirst != "" && entries[0].Path != tt.wantFirst {
				t.Errorf("oldest held = %q, want %q", entries[0].Path, tt.wantFirst)
			}
			if n := len(entries); n > 0 && entries[n-1].Path != "/"+strconv.Itoa(tt.fired) {
				t.Errorf("newest held = %q, want /%d", entries[n-1].Path, tt.fired)
			}
		})
	}
}

// TestTapSince checks the cursor. A cursor never returns an entry twice. It
// never skips an entry that the ring can still hold. It says how many entries
// the ring can no longer give.
func TestTapSince(t *testing.T) {
	t.Parallel()
	// Five entries fired into a ring of three: 3, 4 and 5 are held, and 1 and 2
	// are gone.
	tests := []struct {
		name        string
		after       uint64
		wantSeqs    []uint64
		wantDropped uint64
	}{
		{"from the start", 0, []uint64{3, 4, 5}, 2},
		{"behind the oldest by one", 1, []uint64{3, 4, 5}, 1},
		{"just before the oldest", 2, []uint64{3, 4, 5}, 0},
		{"inside the ring", 3, []uint64{4, 5}, 0},
		{"one behind the newest", 4, []uint64{5}, 0},
		{"at the newest: nothing new", 5, nil, 0},
		{"a cursor from before a restart replays from the start", 99, []uint64{3, 4, 5}, 2},
	}
	tap := tapOf(3, 5)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries, cursor, dropped := tap.Since(tt.after)
			if !slices.Equal(seqs(entries), tt.wantSeqs) {
				t.Errorf("Since(%d) seqs = %v, want %v", tt.after, seqs(entries), tt.wantSeqs)
			}
			if dropped != tt.wantDropped {
				t.Errorf("Since(%d) dropped = %d, want %d", tt.after, dropped, tt.wantDropped)
			}
			if cursor != 5 {
				t.Errorf("Since(%d) cursor = %d, want 5", tt.after, cursor)
			}
		})
	}
}

// TestTapConcurrentWritersAndReader runs concurrent writers and a reader under
// -race. No entry is torn. The ring never holds more than N entries. What the
// reader is given, plus what it is told was dropped, accounts for every Seq
// between its cursors.
func TestTapConcurrentWritersAndReader(t *testing.T) {
	t.Parallel()
	const size, writers, perWriter = 50, 8, 500
	tap := NewTap(size)

	stop := make(chan struct{})
	readerDone := make(chan struct{})
	failed := make(chan string, 1)
	fail := func(msg string) {
		select {
		case failed <- msg:
		default:
		}
	}
	go func() {
		defer close(readerDone)
		var after uint64
		for {
			entries, cursor, dropped := tap.Since(after)
			if len(entries) > size {
				fail("Since returned more than the ring holds: " + strconv.Itoa(len(entries)))
				return
			}
			if uint64(len(entries))+dropped != cursor-after {
				fail("entries plus dropped does not account for every Seq between the cursors")
				return
			}
			for i, e := range entries {
				if e.Path != e.Body {
					fail("a torn entry: " + e.Path + " with body " + e.Body)
					return
				}
				if i > 0 && e.Seq != entries[i-1].Seq+1 {
					fail("a gap inside one read")
					return
				}
			}
			after = cursor
			select {
			case <-stop:
				return
			default:
				runtime.Gosched() // a reader polls, as the caller of the log tool does
			}
		}
	}()

	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range perWriter {
				id := strconv.Itoa(w*perWriter + i)
				tap.record(TapEntry{Path: id, Body: id}, 0)
			}
		})
	}
	wg.Wait()
	close(stop)
	<-readerDone

	select {
	case msg := <-failed:
		t.Fatal(msg)
	default:
	}
	entries, cursor, _ := tap.Since(0)
	if cursor != writers*perWriter {
		t.Fatalf("cursor = %d, want %d: a Seq was reused or lost", cursor, writers*perWriter)
	}
	if len(entries) != size {
		t.Fatalf("held %d entries, want %d", len(entries), size)
	}
	for i, e := range entries {
		if want := cursor - size + 1 + uint64(i); e.Seq != want {
			t.Fatalf("entry %d has Seq %d, want %d: not the newest %d in order", i, e.Seq, want, size)
		}
	}
}

func TestEntryCut(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", bodyLimit+10)
	tests := []struct {
		name          string
		body          string
		bytes         int // the true size that the capture counted
		wantLen       int
		wantTruncated bool
	}{
		{"empty", "", 0, 0, false},
		{"under the cap", "abc", 3, 3, false},
		{"exactly the cap", long[:bodyLimit], bodyLimit, bodyLimit, false},
		{"past the cap is cut and still counted", long, bodyLimit + 10, bodyLimit, true},
		{"bytes the capture already dropped say it was cut", long[:bodyLimit], bodyLimit + 500, bodyLimit, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := TapEntry{Body: tt.body, BodyBytes: tt.bytes, Request: TapRequest{Body: tt.body, BodyBytes: tt.bytes}}.cut()
			if len(e.Body) != tt.wantLen || e.BodyBytes != tt.bytes || e.BodyTruncated != tt.wantTruncated {
				t.Errorf("body %d bytes shown of %d, truncated %v; want %d of %d, %v", len(e.Body), e.BodyBytes, e.BodyTruncated, tt.wantLen, tt.bytes, tt.wantTruncated)
			}
			if len(e.Request.Body) != tt.wantLen || e.Request.BodyTruncated != tt.wantTruncated {
				t.Errorf("request body %d bytes, truncated %v; want %d, %v", len(e.Request.Body), e.Request.BodyTruncated, tt.wantLen, tt.wantTruncated)
			}
		})
	}

	// A body that went past MaxBody was cut, whatever the tap kept of it.
	e := TapEntry{Request: TapRequest{Body: "0123456789", BodyBytes: 10, BodyPastLimit: true}}.cut()
	if e.Request.Body != "0123456789" || !e.Request.BodyTruncated {
		t.Errorf("a body past MaxBody: %q, truncated %v; want it whole and truncated", e.Request.Body, e.Request.BodyTruncated)
	}
}

// TestEntryCutHeadersAndPath checks that the tap keeps a request's headers and target within
// their limits, and marks the entry when it cuts either. A request that fits is kept as it was,
// the same map and the same bytes. The cases are the shapes that blow up the tap: one very
// long header, and very many headers that are each below the limit of one value.
func TestEntryCutHeadersAndPath(t *testing.T) {
	t.Parallel()
	many := func(n, size int) http.Header {
		h := http.Header{}
		for i := range n {
			h.Set(fmt.Sprintf("X-Header-%03d", i), strings.Repeat("v", size))
		}
		return h
	}
	tests := []struct {
		name          string
		headers       http.Header
		path          string
		wantCut       bool // the headers were cut
		wantPathCut   bool
		wantHeaderMin int // the headers kept hold at least this many bytes
	}{
		{name: "a normal request", headers: http.Header{"Host": {"localhost"}, "Accept": {"*/*"}, "User-Agent": {"curl/8"}}, path: "/pets?limit=2"},
		{name: "no headers", headers: http.Header{}, path: "/"},
		{name: "headers exactly at the limit", headers: many(headersLimit/headerValueLimit, headerValueLimit-len("X-Header-000")), path: "/"},
		{name: "one header of 1 MiB", headers: http.Header{"X-Big": {strings.Repeat("v", 1<<20)}}, path: "/", wantCut: true, wantHeaderMin: headerValueLimit},
		{name: "500 headers of 2 KiB", headers: many(500, 2<<10), path: "/", wantCut: true, wantHeaderMin: headersLimit - 2<<10 - 20},
		{name: "300 headers of 4 KiB", headers: many(300, 4<<10), path: "/", wantCut: true, wantHeaderMin: headersLimit - 4<<10 - 20},
		{name: "a target at the limit", headers: http.Header{}, path: "/" + strings.Repeat("p", pathLimit-1)},
		{name: "a target of 1 MiB", headers: http.Header{}, path: "/" + strings.Repeat("p", 1<<20), wantPathCut: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			before := tt.headers.Clone()
			e := TapEntry{Path: tt.path, Request: TapRequest{Headers: tt.headers}}.cut()

			size := 0
			for name, values := range e.Request.Headers {
				for _, v := range values {
					size += len(name) + len(v)
					if len(v) > headerValueLimit {
						t.Errorf("header %s keeps a value of %d bytes, want at most %d", name, len(v), headerValueLimit)
					}
				}
			}
			if size > headersLimit {
				t.Errorf("the headers kept hold %d bytes, want at most %d", size, headersLimit)
			}
			if size < tt.wantHeaderMin {
				t.Errorf("the headers kept hold %d bytes, want at least %d: more than the limit needed was dropped", size, tt.wantHeaderMin)
			}
			if e.Request.HeadersTruncated != tt.wantCut {
				t.Errorf("HeadersTruncated = %v, want %v", e.Request.HeadersTruncated, tt.wantCut)
			}
			if !tt.wantCut && !reflect.DeepEqual(e.Request.Headers, before) {
				t.Errorf("headers = %v, want them as they were: %v", e.Request.Headers, before)
			}
			if !reflect.DeepEqual(tt.headers, before) {
				t.Error("cut changed the map it was given, which -v prints from")
			}
			if len(e.Path) > pathLimit {
				t.Errorf("the target kept is %d bytes, want at most %d", len(e.Path), pathLimit)
			}
			if e.PathTruncated != tt.wantPathCut {
				t.Errorf("PathTruncated = %v, want %v", e.PathTruncated, tt.wantPathCut)
			}
			if !tt.wantPathCut && e.Path != tt.path {
				t.Errorf("Path = %q, want it as it was", e.Path)
			}
		})
	}
}

// TestTapKeepsLargeHeadersWithinTheLimit sends a request through a server, as a client would,
// and holds what the tap kept to the limits while -v still prints what the request carried.
func TestTapKeepsLargeHeadersWithinTheLimit(t *testing.T) {
	t.Parallel()
	tap := NewTap(10)
	log := &lockedBuffer{}
	s := newTestServer(t, "verbose.jsonnet", Options{Tap: tap, Log: LogVerbose, ErrOut: log})
	r := httptest.NewRequest("GET", "/ok", nil)
	for i := range 500 {
		r.Header.Set(fmt.Sprintf("X-Header-%03d", i), strings.Repeat("v", 2<<10))
	}
	s.ServeHTTP(httptest.NewRecorder(), r)

	entries, _, _ := tap.Since(0)
	if len(entries) != 1 {
		t.Fatalf("the tap holds %d entries, want 1", len(entries))
	}
	kept := 0
	for name, values := range entries[0].Request.Headers {
		for _, v := range values {
			kept += len(name) + len(v)
		}
	}
	if kept > headersLimit || !entries[0].Request.HeadersTruncated {
		t.Errorf("the tap kept %d bytes of headers, truncated %v; want at most %d, marked", kept, entries[0].Request.HeadersTruncated, headersLimit)
	}
	if n := strings.Count(log.String(), "< X-Header-"); n != 500 {
		t.Errorf("-v printed %d of the 500 headers the request carried, want all of them", n)
	}
}

// TestEntryCutTrace checks that the trace is cut at its own, larger limit. The
// entry marks the cut and keeps the true size.
func TestEntryCutTrace(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("t", traceLimit+10)
	tests := []struct {
		name          string
		trace         string
		wantLen       int
		wantTruncated bool
	}{
		{"none", "", 0, false},
		{"past the body limit, kept whole", long[:bodyLimit+1], bodyLimit + 1, false},
		{"exactly the trace limit", long[:traceLimit], traceLimit, false},
		{"past the trace limit is cut and marked", long, traceLimit, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := TapEntry{Trace: tt.trace, TraceBytes: len(tt.trace)}.cut()
			if len(e.Trace) != tt.wantLen || e.TraceBytes != len(tt.trace) || e.TraceTruncated != tt.wantTruncated {
				t.Errorf("trace %d bytes of %d, truncated %v; want %d of %d, %v", len(e.Trace), e.TraceBytes, e.TraceTruncated, tt.wantLen, len(tt.trace), tt.wantTruncated)
			}
		})
	}
}

// matchedPattern returns the pattern that an entry matched, or "" if none did.
func matchedPattern(e TapEntry) string {
	if e.Matched == nil {
		return ""
	}
	return e.Matched.Pattern
}

func tapped(t *testing.T, router string, opts Options) *Server {
	t.Helper()
	opts.Tap = NewTap(10)
	opts.ErrOut = io.Discard
	return newTestServer(t, router, opts)
}

func send(s *Server, method, target, body, contentType string) {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	s.ServeHTTP(httptest.NewRecorder(), r)
}

// TestTapRecordsEveryOutcome checks that every way a request can end appears in
// the tap with its status and marker.
func TestTapRecordsEveryOutcome(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		method      string
		target      string
		body        string
		contentType string
		wantStatus  int
		wantMarker  string
		wantPattern string
		wantRead    bool
	}{
		{"a route's own 200", "GET", "/ok", "", "", 200, "", "/ok", true},
		{"no route: 404", "GET", "/nope", "", "", 404, "not-found", "", true},
		{"a route that lacks the method: 405", "POST", "/ok", "", "", 405, "method-not-allowed", "/ok", true},
		{"a body over the cap: 413", "POST", "/echo", strings.Repeat("x", 100), "text/plain", 413, "too-large", "/echo", true},
		{"a body that is not JSON: 400", "POST", "/echo", "{nope", "application/json", 400, "bad-request", "/echo", true},
		{"a config error: 500", "GET", "/boom", "", "", 500, "config-error", "/boom", true},
		{"a rejection: 500", "GET", "/reject", "", "", 500, "rejected", "/reject", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := tapped(t, "verbose.jsonnet", Options{MaxBody: 10})
			send(s, tt.method, tt.target, tt.body, tt.contentType)

			entries, _, _ := s.tap.Since(0)
			if len(entries) != 1 {
				t.Fatalf("tap holds %d entries after one request, want 1", len(entries))
			}
			e := entries[0]
			if e.Status != tt.wantStatus || e.Marker != tt.wantMarker {
				t.Errorf("status %d marker %q, want %d %q", e.Status, e.Marker, tt.wantStatus, tt.wantMarker)
			}
			if got := matchedPattern(e); got != tt.wantPattern {
				t.Errorf("matched %q, want %q", got, tt.wantPattern)
			}
			if e.Request.BodyRead != tt.wantRead {
				t.Errorf("Request.BodyRead = %v, want %v", e.Request.BodyRead, tt.wantRead)
			}
			if e.Method != tt.method || e.Path != tt.target || e.Proto != "HTTP/1.1" {
				t.Errorf("%s %s %s: want %s %s HTTP/1.1", e.Method, e.Path, e.Proto, tt.method, tt.target)
			}
			// The check is not > 0, because on Windows the clock ticks coarsely
			// and a fast answer measures 0.
			if e.Seq != 1 || e.Time.IsZero() || e.DurationMs < 0 {
				t.Errorf("seq %d time %v duration %vms: want 1, set, not negative", e.Seq, e.Time, e.DurationMs)
			}
		})
	}
}

// TestAnUnroutedBodyIsRecordedNotJudged checks that a 404 or a 405 records the
// body that was sent, because that body is most often what the caller got
// wrong. It only records the body. A body that a matched route would answer
// with a 400 or a 413 leaves the 404 or 405 as it is. The response is the same
// byte for byte whether or not anything is recording.
func TestAnUnroutedBodyIsRecordedNotJudged(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("y", 6000)
	tests := []struct {
		name        string
		maxBody     int64
		method      string
		target      string
		body        string
		contentType string
		wantStatus  int
		wantBody    string // what the entry shows
		wantBytes   int
	}{
		{"a 404's JSON body", 0, "POST", "/nope", `{"n":1}`, "application/json", 404, `{"n":1}`, 7},
		{"a 405's body", 0, "POST", "/ok", "hello", "text/plain", 405, "hello", 5},
		{"no body at all", 0, "GET", "/nope", "", "", 404, "", 0},
		{"not JSON under a JSON type: a 404, not a 400", 0, "POST", "/nope", "{nope", "application/json", 404, "{nope", 5},
		{"not UTF-8: a 405, not a 400", 0, "PUT", "/echo", "\xff\xfe", "application/octet-stream", 405, "\xff\xfe", 2},
		{"past the tap's cap: cut, and counted", 0, "POST", "/nope", big, "text/plain", 404, big[:bodyLimit], 6000},
		// The read goes up to one byte past MaxBody, where it stops, as it does
		// for a 413. The entry counts MaxBody bytes and marks the body as going
		// past the limit.
		{"over MaxBody: a 404, not a 413", 10, "POST", "/nope", strings.Repeat("x", 100), "text/plain", 404, strings.Repeat("x", 10), 10},
		{"over a MaxBody past the tap's cap", bodyLimit + 100, "POST", "/nope", big, "text/plain", 404, big[:bodyLimit], bodyLimit + 100},
		{"exactly MaxBody is not past it", 5, "POST", "/nope", "12345", "text/plain", 404, "12345", 5},
		{"a CORS preflight", 0, "OPTIONS", "/ok", "hello", "text/plain", 204, "hello", 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fire := func(s *Server) *httptest.ResponseRecorder {
				r := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
				if tt.contentType != "" {
					r.Header.Set("Content-Type", tt.contentType)
				}
				if tt.method == "OPTIONS" {
					r.Header.Set("Origin", "http://localhost:3000")
					r.Header.Set("Access-Control-Request-Method", "GET")
				}
				w := httptest.NewRecorder()
				s.ServeHTTP(w, r)
				return w
			}
			s := tapped(t, "verbose.jsonnet", Options{MaxBody: tt.maxBody, CORS: true})
			got := fire(s)
			plain := fire(newTestServer(t, "verbose.jsonnet", Options{MaxBody: tt.maxBody, CORS: true}))
			if got.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", got.Code, tt.wantStatus, got.Body.String())
			}
			if got.Code != plain.Code || got.Body.String() != plain.Body.String() {
				t.Errorf("with the tap: %d %s; without: %d %s. Recording must not change the response", got.Code, got.Body, plain.Code, plain.Body)
			}

			entries, _, _ := s.tap.Since(0)
			req := entries[0].Request
			if !req.BodyRead || req.Body != tt.wantBody || req.BodyBytes != tt.wantBytes {
				t.Errorf("request body read=%v %q (%d bytes), want read %q (%d bytes)", req.BodyRead, req.Body, req.BodyBytes, tt.wantBody, tt.wantBytes)
			}
			pastLimit := tt.maxBody > 0 && len(tt.body) > int(tt.maxBody)
			if want := tt.wantBytes > len(tt.wantBody) || pastLimit; req.BodyTruncated != want {
				t.Errorf("BodyTruncated = %v, want %v", req.BodyTruncated, want)
			}
			if req.BodyPastLimit != pastLimit {
				t.Errorf("BodyPastLimit = %v, want %v", req.BodyPastLimit, pastLimit)
			}
		})
	}
}

func TestTapEntryCarriesTheExchange(t *testing.T) {
	t.Parallel()
	s := tapped(t, "verbose.jsonnet", Options{})
	r := httptest.NewRequest("POST", "/echo?x=1", strings.NewReader(`{"n":42}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer sk-live-123")
	s.ServeHTTP(httptest.NewRecorder(), r)

	entries, _, _ := s.tap.Since(0)
	e := entries[0]
	if e.Path != "/echo?x=1" {
		t.Errorf("Path = %q, want the request target with its query", e.Path)
	}
	if got := e.Request.Headers.Get("Host"); got != "example.com" {
		t.Errorf("Host = %q, want example.com: net/http strips it out of r.Header and the tap puts it back", got)
	}
	if got := e.Request.Headers.Get("Authorization"); got != "Bearer sk-live-123" {
		t.Errorf("Authorization = %q, want it verbatim", got)
	}
	if e.Request.Body != `{"n":42}` || e.Request.BodyBytes != 8 {
		t.Errorf("request body %q (%d bytes), want the JSON as sent", e.Request.Body, e.Request.BodyBytes)
	}
	if !strings.Contains(e.Body, `"n":42`) || e.Headers.Get("Content-Type") == "" {
		t.Errorf("response %q %v, want the echoed body and its headers", e.Body, e.Headers)
	}
}

func TestTapRecordsTheTrace(t *testing.T) {
	t.Parallel()
	s := tapped(t, "verbose.jsonnet", Options{})
	send(s, "GET", "/trace", "", "")
	entries, _, _ := s.tap.Since(0)
	if e := entries[0]; !strings.Contains(e.Trace, "handled GET /trace") {
		t.Errorf("trace %q, want the std.trace output", e.Trace)
	}
}

// TestTapCapsBodies checks that a body past the cap is stored cut, with its
// true size.
func TestTapCapsBodies(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("y", 6000)
	tests := []struct {
		name         string
		fire         func(s *Server)
		wantReq      int
		wantReqBytes int
		wantRespCut  bool
	}{
		{"a request with a big body", func(s *Server) { send(s, "POST", "/echo", big, "text/plain") }, bodyLimit, 6000, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := tapped(t, "verbose.jsonnet", Options{})
			tt.fire(s)
			entries, _, _ := s.tap.Since(0)
			e := entries[0]
			if len(e.Request.Body) != tt.wantReq || e.Request.BodyBytes != tt.wantReqBytes {
				t.Errorf("request body %d bytes shown of %d, want %d of %d", len(e.Request.Body), e.Request.BodyBytes, tt.wantReq, tt.wantReqBytes)
			}
			if cut := len(e.Body) < e.BodyBytes; cut != tt.wantRespCut || len(e.Body) > bodyLimit || e.BodyTruncated != cut {
				t.Errorf("response body %d of %d bytes: cut=%v truncated=%v, want cut=%v and at most %d shown", len(e.Body), e.BodyBytes, cut, e.BodyTruncated, tt.wantRespCut, bodyLimit)
			}
		})
	}
}

// TestTapIsOffByDefault checks that off means off. There is no tap, and no
// Capture is allocated for a request that nobody asked to see.
func TestTapIsOffByDefault(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "verbose.jsonnet", Options{})
	if s.tap != nil {
		t.Error("Options{} gave a tap")
	}
	send(s, "GET", "/ok", "", "") // must not touch a nil tap
}

// TestTapRecordsATimeout checks that a timeout is recorded with its request.
// Nothing is still writing to the capture when it is recorded. Evaluation is
// synchronous, so the VM and its trace buffer are fully done before evaluate
// returns, and before serve returns.
func TestTapRecordsATimeout(t *testing.T) {
	s := tapped(t, "rails.jsonnet", Options{VMs: 1})
	// This is set after the load, so the bound applies to the route and not
	// to the load as well.
	s.timeout = 20 * time.Millisecond

	send(s, "GET", "/slow", "", "")
	entries, _, _ := s.tap.Since(0)
	if len(entries) != 1 {
		t.Fatalf("tap holds %d entries, want 1", len(entries))
	}
	e := entries[0]
	if e.Status != 504 || e.Marker != "timeout" || matchedPattern(e) != "/slow" {
		t.Errorf("timeout entry = %d %q %q, want 504 timeout /slow", e.Status, e.Marker, matchedPattern(e))
	}
}

// TestTapRecordsAClientThatWentAway checks that a client that goes away before
// a VM is free is recorded with status 0, not lost. It is a real request that
// got no answer. This is ordinary backpressure from the blocking Get of the
// pool, and --timeout plays no part in it. A timeout stops its evaluation, so a
// timed-out request never holds a VM past its own end.
func TestTapRecordsAClientThatWentAway(t *testing.T) {
	s := tapped(t, "rails.jsonnet", Options{VMs: 1})

	done := make(chan struct{})
	go func() {
		defer close(done)
		send(s, "GET", "/slow", "", "") // occupies the only VM for ~0.35s
	}()
	for !busy(s) { // until the goroutine above has the VM
		runtime.Gosched()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r := httptest.NewRequest("GET", "/fast", nil).WithContext(ctx)
	s.ServeHTTP(httptest.NewRecorder(), r)
	<-done

	// The context of /fast expires (100ms) well before /slow finishes on its
	// own (~0.35s). So /fast is recorded first. A request is recorded when it
	// finishes, not when it starts.
	entries, _, _ := s.tap.Since(0)
	if len(entries) != 2 {
		t.Fatalf("tap holds %d entries, want 2", len(entries))
	}
	if gone := entries[0]; gone.Status != 0 || gone.Marker != "" || gone.Path != "/fast" {
		t.Errorf("entry = status %d marker %q %s, want status 0 for /fast", gone.Status, gone.Marker, gone.Path)
	}
	if gone := entries[0]; gone.Headers == nil {
		t.Error("response headers = nil for a response never written, want an empty set: JSON null is not the object `liar mcp`'s log tool promises")
	}
	if slow := entries[1]; slow.Path != "/slow" || slow.Status != http.StatusOK {
		t.Errorf("entry = status %d %s, want 200 for /slow, finishing on its own with no timeout set", slow.Status, slow.Path)
	}
}

// TestTapUnderConcurrentRequests tests the tap the way the request path is
// used. The tap sits on that path, so the test sends requests from several
// clients at once, under -race, through a real server.
func TestTapUnderConcurrentRequests(t *testing.T) {
	t.Parallel()
	s := tapped(t, "verbose.jsonnet", Options{VMs: 4})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 10 {
				w := httptest.NewRecorder()
				s.ServeHTTP(w, httptest.NewRequest("GET", "/ok", nil))
				if w.Code != http.StatusOK {
					t.Errorf("status = %d, want 200", w.Code)
				}
			}
		})
	}
	wg.Wait()
	entries, cursor, _ := s.tap.Since(0)
	if cursor != 80 || len(entries) != 10 {
		t.Fatalf("cursor %d with %d held, want 80 with the newest 10", cursor, len(entries))
	}
}

// TestTapRecordsTheBodyWhileTheRouterFails checks that a router that does not
// load still has its request body read into the tap, as a 404 does.
func TestTapRecordsTheBodyWhileTheRouterFails(t *testing.T) {
	t.Parallel()
	tap := NewTap(10)
	s := New(Options{Eval: eval.Options{RouterPath: fixtureDir + "malformed.jsonnet"}, Tap: tap, ErrOut: io.Discard})
	send(s, "POST", "/anything", `{"sent":true}`, "application/json")
	entries, _, _ := tap.Since(0)
	if len(entries) != 1 {
		t.Fatalf("tap holds %d entries, want 1", len(entries))
	}
	if e := entries[0]; e.Marker != "config-error" || !e.Request.BodyRead || e.Request.Body != `{"sent":true}` || e.Request.BodyBytes != 13 {
		t.Errorf("marker %q, body read %v %q (%d bytes); want config-error and the body read", e.Marker, e.Request.BodyRead, e.Request.Body, e.Request.BodyBytes)
	}
}
