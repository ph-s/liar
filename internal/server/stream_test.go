package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// Each format writes its chunks as that format frames them. The response
// carries the status and headers of the route, and liar adds nothing.
func TestStreamWritesEachFormat(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path, contentType string
		status            int
		body              string
	}{
		{"/sse", "text/event-stream", 200,
			"data: hello\n\n" +
				`data: {"delta":"a b","n":[1,2]}` + "\n\n" +
				"event: note\nid: 7\nretry: 1500\ndata: two\ndata: lines\ndata: and\ndata: three\n\n" +
				"data: \n\n"},
		{"/sse-no-data", "text/event-stream", 200, "retry: 3000\n\n" + "id: 9\n\n" + "id: 10\nretry: 0\n\n"},
		{"/sse-null", "text/event-stream", 200, "data: null\n\n"},
		{"/sse-comment", "text/event-stream", 200, ": ping\n\n" + ": two\n: lines\nevent: tick\ndata: 1\n\n" + ":\n\n"},
		{"/ndjson", "application/x-ndjson", 200, `{"delay":9,"done":false}` + "\n" + `"a string"` + "\n" + `[1,null,true]` + "\n"},
		{"/jsonl", "application/jsonl", 200, `{"a":1}` + "\n"},
		{"/text", "text/plain; charset=utf-8", 200, "Hello, world\n"},
		{"/json-pieces", "application/json", 200, "[1,2]"},
		{"/empty", "text/plain; charset=utf-8", 201, ""},
	}
	s := newTestServer(t, "stream.jsonnet", Options{})
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			w := do(t, s, "GET", tt.path, "")
			if w.Code != tt.status || w.Body.String() != tt.body {
				t.Errorf("GET %s = %d %q, want %d %q", tt.path, w.Code, w.Body.String(), tt.status, tt.body)
			}
			if got := w.Header().Get("Content-Type"); got != tt.contentType {
				t.Errorf("Content-Type = %q, want %q", got, tt.contentType)
			}
			if got := w.Header().Get(LiarHeader); got != "" {
				t.Errorf("Liar = %q, want none: the stream is the route's", got)
			}
		})
	}
}

// A stream that cannot be written is a config error naming the route and the
// chunk, served before any of it is sent.
func TestStreamRefusals(t *testing.T) {
	t.Parallel()
	tests := []struct{ path, want string }{
		{"/both", "route GET /both: an envelope has a body or a stream, not both"},
		{"/no-type", "route GET /no-type: a stream needs a Content-Type in headers"},
		{"/bodiless", "route GET /bodiless: status 204 has no body, so it cannot have a stream"},
		{"/not-array", "route GET /not-array: stream must be an array of chunks { data, delay }, got object"},
		{"/bare-chunk", "route GET /bare-chunk: stream[1] must be an object { data, delay }, got number"},
		{"/no-data", "route GET /no-data: stream[0] has no data; data is required, or under text/event-stream a comment, retry or id"},
		{"/sse-no-data-delay", "route GET /sse-no-data-delay: stream[0] has no data; data is required, or under text/event-stream a comment, retry or id"},
		{"/event-alone", "route GET /event-alone: stream[0] has an event and no data; an event with no data is never dispatched, so give it data"},
		{"/comment-in-ndjson", "route GET /comment-in-ndjson: stream[0] has unknown field(s) comment;"},
		{"/comment-type", "route GET /comment-type: stream[0].comment must be a string, got number"},
		{"/unknown-key", "route GET /unknown-key: stream[0] has unknown field(s) evnt;"},
		{"/event-in-ndjson", "route GET /event-in-ndjson: stream[0] has unknown field(s) event; a chunk has data and delay, and under text/event-stream event, id, retry and comment"},
		{"/text-object", "route GET /text-object: stream[1].data must be a string for Content-Type text/plain; charset=utf-8, got object"},
		{"/delay-negative", "route GET /delay-negative: stream[0].delay -1 ms is out of range (0-300000)"},
		{"/delay-too-long", "route GET /delay-too-long: stream[0].delay 300001 ms is out of range (0-300000)"},
		{"/delay-type", "route GET /delay-type: stream[0].delay must be a number of milliseconds, got string"},
		{"/id-newline", "route GET /id-newline: stream[0].id must be on one line, and it holds a line break or a NUL"},
		{"/retry-negative", "route GET /retry-negative: stream[0].retry -1 ms must not be negative"},
		{"/retry-too-long", "route GET /retry-too-long: stream[0].retry 1e+30 ms is out of range (0-2147483647)"},
		{"/text-null", "route GET /text-null: stream[0].data must be a string for Content-Type text/plain; charset=utf-8, got null"},
		{"/event-null", "route GET /event-null: stream[0].event must be a string, got null"},
		{"/id-null", "route GET /id-null: stream[0].id must be a string, got null"},
		{"/comment-null", "route GET /comment-null: stream[0].comment must be a string, got null"},
	}
	s := newTestServer(t, "stream.jsonnet", Options{})
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			w := do(t, s, "GET", tt.path, "")
			if w.Code != http.StatusInternalServerError || w.Header().Get(LiarHeader) != string(tagConfigError) {
				t.Errorf("status %d, Liar %q, want 500 config-error", w.Code, w.Header().Get(LiarHeader))
			}
			if !strings.HasPrefix(w.Body.String(), tt.want) {
				t.Errorf("body:\n%s\nwant it to start with:\n%s", w.Body.String(), tt.want)
			}
		})
	}
}

// timedWrite is one Write that a response got. at is the time of the Write,
// measured from the start of the request.
type timedWrite struct {
	at    time.Duration
	bytes string
}

// timedWriter records each Write with the time it was made, and it records each
// Flush. In a synctest bubble the times are exact.
type timedWriter struct {
	*httptest.ResponseRecorder
	start   time.Time
	mu      sync.Mutex
	writes  []timedWrite
	flushes int
}

func newTimedWriter() *timedWriter {
	return &timedWriter{ResponseRecorder: httptest.NewRecorder(), start: time.Now()}
}

func (w *timedWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	w.writes = append(w.writes, timedWrite{time.Since(w.start), string(b)})
	w.mu.Unlock()
	return w.ResponseRecorder.Write(b)
}

func (w *timedWriter) Flush() {
	w.mu.Lock()
	w.flushes++
	w.mu.Unlock()
	w.ResponseRecorder.Flush()
}

func (w *timedWriter) snapshot() ([]timedWrite, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]timedWrite(nil), w.writes...), w.flushes
}

// Each chunk is written after its own delay and flushed as it is written. A
// client then reads the chunk at that time and not when the stream ends. The
// delay of the envelope holds the headers back.
func TestStreamPacesAndFlushesEachChunk(t *testing.T) {
	tests := []struct {
		name, path string
		want       []timedWrite
	}{
		{"chunk delays", "/paced?ms=40", []timedWrite{{0, "a"}, {40 * time.Millisecond, "b"}, {80 * time.Millisecond, "c"}}},
		{"no delays", "/paced", []timedWrite{{0, "a"}, {0, "b"}, {0, "c"}}},
		{"the envelope's delay first", "/late", []timedWrite{{30 * time.Millisecond, "x"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newTestServer(t, "stream.jsonnet", Options{})
				w := newTimedWriter()
				s.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
				writes, flushes := w.snapshot()
				if len(writes) != len(tt.want) {
					t.Fatalf("writes = %v, want %v", writes, tt.want)
				}
				for i := range tt.want {
					if writes[i] != tt.want[i] {
						t.Errorf("write %d = %v, want %v", i, writes[i], tt.want[i])
					}
				}
				// There is one flush for the headers and one for each chunk.
				if want := len(tt.want) + 1; flushes != want {
					t.Errorf("flushes = %d, want %d", flushes, want)
				}
			})
		})
	}
}

// A stream is not evaluation. A stream far longer than --timeout is not a 504
// and is not cut short. It holds no VM, so a second request on a pool of one is
// answered while the stream runs.
func TestStreamIsNotBoundedByTimeoutAndHoldsNoVM(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newTestServer(t, "stream.jsonnet", Options{VMs: 1, Timeout: 10 * time.Millisecond})
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- do(t, s, "GET", "/paced?ms=1000", "") }()
		synctest.Wait()

		start := time.Now()
		if w := do(t, s, "GET", "/text", ""); w.Code != http.StatusOK {
			t.Fatalf("/text during the stream = %d: %s", w.Code, w.Body.String())
		}
		if waited := time.Since(start); waited != 0 {
			t.Errorf("/text waited %s for a VM the stream should not hold", waited)
		}
		w := <-done
		if w.Code != http.StatusOK || w.Body.String() != "abc" {
			t.Errorf("stream = %d %q, want 200 \"abc\"", w.Code, w.Body.String())
		}
	})
}

// A client that goes away in the middle of a stream stops the stream. Nothing
// more is written, and the log keeps how far the stream got.
func TestStreamStopsWhenTheClientGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := tapped(t, "stream.jsonnet", Options{})
		ctx, cancel := context.WithCancel(context.Background())
		w := newTimedWriter()
		served := make(chan struct{})
		go func() {
			s.ServeHTTP(w, httptest.NewRequest("GET", "/paced?ms=100", nil).WithContext(ctx))
			close(served)
		}()
		time.Sleep(150 * time.Millisecond) // past "b", before "c"
		cancel()
		<-served
		time.Sleep(time.Second)

		writes, _ := w.snapshot()
		if len(writes) != 2 || writes[1].bytes != "b" {
			t.Fatalf("writes = %v, want a and b only", writes)
		}
		entries, _, _ := s.tap.Since(0)
		st := entries[0].Stream
		if entries[0].Status != http.StatusOK || st == nil || st.Chunks != 3 || st.Written != 2 || st.Last != "b" {
			t.Errorf("tap entry status %d stream %+v, want 200 and 2 of 3 written, last b", entries[0].Status, st)
		}
	})
}

// EndWaits ends a wait that is under way, whether it is the wait of a chunk or
// of the envelope, and nothing more is written. A server that shuts down is
// then not held by a response that has minutes left. A wait that starts after
// EndWaits ends at once.
func TestEndWaitsCutsAResponseThatIsWaiting(t *testing.T) {
	tests := []struct {
		name, path string
		// before is the time after the start of the request at which EndWaits is
		// called.
		before time.Duration
		// status is what the log keeps. It is 0 if no header was written.
		status int
		writes []string
	}{
		{"between two chunks", "/paced?ms=100", 150 * time.Millisecond, http.StatusOK, []string{"a", "b"}},
		{"in the envelope's delay", "/late", 10 * time.Millisecond, 0, nil},
		{"before the request", "/paced?ms=100", -time.Millisecond, http.StatusOK, []string{"a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := tapped(t, "stream.jsonnet", Options{})
				if tt.before < 0 {
					s.EndWaits()
				}
				w := newTimedWriter()
				served := make(chan struct{})
				start := time.Now()
				go func() {
					s.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
					close(served)
				}()
				if tt.before >= 0 {
					time.Sleep(tt.before)
					s.EndWaits()
				}
				<-served
				if took := time.Since(start); took != max(tt.before, 0) {
					t.Errorf("the request ended after %s, want %s: it waited on", took, max(tt.before, 0))
				}

				writes, _ := w.snapshot()
				var got []string
				for _, wr := range writes {
					got = append(got, wr.bytes)
				}
				if !slices.Equal(got, tt.writes) {
					t.Errorf("writes = %q, want %q", got, tt.writes)
				}
				entries, _, _ := s.tap.Since(0)
				if entries[0].Status != tt.status {
					t.Errorf("tap entry status = %d, want %d", entries[0].Status, tt.status)
				}
			})
		})
	}
}

// A stream is open in the tap from its headers to its end. The tap keeps the
// progress as each chunk goes out. After the stream ends, it is an entry and is
// no longer open. A HEAD request writes no chunk and is never open.
func TestStreamIsOpenInTheTapUntilItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := tapped(t, "stream.jsonnet", Options{})
		served := make(chan struct{})
		go func() {
			do(t, s, "GET", "/paced?ms=100", "")
			close(served)
		}()
		for _, want := range []TapStream{
			{Chunks: 3, Written: 1, First: "a", FirstBytes: 1, Last: "a", LastBytes: 1},
			{Chunks: 3, Written: 2, First: "a", FirstBytes: 1, Last: "b", LastBytes: 1},
		} {
			synctest.Wait()
			read := s.tap.Read(0)
			if len(read.Entries) != 0 || len(read.Open) != 1 || read.Open[0].Stream != want {
				t.Fatalf("tap with %d written = %d entries, open %+v; want none and %+v", want.Written, len(read.Entries), read.Open, want)
			}
			time.Sleep(100 * time.Millisecond)
		}
		<-served
		read := s.tap.Read(0)
		if len(read.Open) != 0 || len(read.Entries) != 1 || read.Entries[0].Stream.Written != 3 {
			t.Fatalf("tap once ended = %d entries, open %+v; want one entry with 3 written and none open", len(read.Entries), read.Open)
		}

		do(t, s, "HEAD", "/paced?ms=100", "")
		if read := s.tap.Read(read.Cursor); len(read.Open) != 0 || len(read.Entries) != 1 {
			t.Errorf("tap after HEAD = %d entries, open %+v; want its entry and none open", len(read.Entries), read.Open)
		}
	})
}

// countWatcher calls onWrite at each Write and onFlush at each Flush, before it
// passes them on. These are the moments when bytes that the server wrote can
// start to reach the client.
type countWatcher struct {
	*httptest.ResponseRecorder
	onWrite func(b []byte)
	onFlush func()
}

func (w *countWatcher) Write(b []byte) (int, error) {
	w.onWrite(b)
	return w.ResponseRecorder.Write(b)
}

func (w *countWatcher) Flush() {
	w.onFlush()
	w.ResponseRecorder.Flush()
}

// The tap counts a chunk before the write that completes it and before the
// flush that sends it. A client that has a chunk and then reads the log
// therefore finds the chunk counted. The first chunk of /big, 5000 bytes, is
// larger than the write buffer of net/http, so part of it reaches the client
// during a write.
func TestStreamCountsAChunkBeforeAClientCanHoldIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path   string
		chunks []int // the size of each chunk, in bytes
	}{
		{"/paced", []int{1, 1, 1}},
		{"/big", []int{5000, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			s := tapped(t, "stream.jsonnet", Options{})
			// counted is what the tap counts now. It is -1 before the stream is open.
			counted := func() int {
				if open := s.tap.Read(0).Open; len(open) == 1 {
					return open[0].Stream.Written
				}
				return -1
			}
			// complete is the number of chunks that the first n bytes hold in full.
			complete := func(n int) int {
				done := 0
				for _, size := range tt.chunks {
					if n < size {
						break
					}
					n -= size
					done++
				}
				return done
			}
			var sent int
			var flushes []int
			w := &countWatcher{ResponseRecorder: httptest.NewRecorder()}
			w.onWrite = func(b []byte) {
				sent += len(b)
				if got := counted(); got < complete(sent) {
					t.Errorf("a write completed chunk %d after %d bytes, when the tap counted %d", complete(sent), sent, got)
				}
			}
			w.onFlush = func() {
				// The flush for the headers comes before the stream is open. It is
				// not the flush of a chunk.
				if got := counted(); got >= 0 {
					flushes = append(flushes, got)
				}
			}
			s.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
			var want []int
			for i := range tt.chunks {
				want = append(want, i+1)
			}
			if !slices.Equal(flushes, want) {
				t.Errorf("chunks the tap counted at each chunk's flush = %v, want %v", flushes, want)
			}
		})
	}
}

// failingWriter fails its failAt-th Write, counted from 1, and every Write
// after it. A connection to a client that went away does the same.
type failingWriter struct {
	*httptest.ResponseRecorder
	writes, failAt int
}

func (w *failingWriter) Write(b []byte) (int, error) {
	w.writes++
	if w.writes >= w.failAt {
		return 0, errors.New("the client went away")
	}
	return w.ResponseRecorder.Write(b)
}

// A chunk whose write fails is not counted, in the tap or under -v. This holds
// even if the write failed on the last byte, after the tap had counted the
// chunk. /big writes each chunk as all but its last byte, and then the last
// byte.
func TestStreamDoesNotCountAChunkWhoseWriteFailed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		failAt  int
		written int
		verbose string
	}{
		{"the first chunk's first bytes", 1, 0, "* stream: 0 of 2 chunks written\n"},
		{"the first chunk's last byte", 2, 0, "* stream: 0 of 2 chunks written\n"},
		{"the second chunk's first bytes", 3, 1, "* stream: 1 of 2 chunks written\n"},
		{"the second chunk's last byte", 4, 1, "* stream: 1 of 2 chunks written\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			tap := NewTap(1)
			s := newTestServer(t, "stream.jsonnet", Options{Log: LogVerbose, ErrOut: &stderr, Tap: tap})
			s.ServeHTTP(&failingWriter{ResponseRecorder: httptest.NewRecorder(), failAt: tt.failAt}, httptest.NewRequest("GET", "/big", nil))

			read := tap.Read(0)
			if len(read.Open) != 0 || len(read.Entries) != 1 || read.Entries[0].Stream == nil {
				t.Fatalf("tap = %d entries, open %+v; want one entry with a stream and none open", len(read.Entries), read.Open)
			}
			st := *read.Entries[0].Stream
			want := TapStream{Chunks: 2, Written: tt.written}
			if tt.written == 1 {
				first := strings.Repeat("y", bodyLimit)
				want.First, want.FirstBytes, want.Last, want.LastBytes = first, 5000, first, 5000
			}
			if st != want {
				// The message shows sizes and not the chunks, because the first
				// chunk is 4 KiB of y.
				t.Errorf("tap stream: %d of %d written, first %d bytes, last %d bytes; want %d of %d, first %d, last %d",
					st.Written, st.Chunks, st.FirstBytes, st.LastBytes, want.Written, want.Chunks, want.FirstBytes, want.LastBytes)
			}
			if !strings.Contains(stderr.String(), tt.verbose) {
				t.Errorf("-v block:\n%s\nwant it to contain %q", stderr.String(), tt.verbose)
			}
		})
	}
}

// -v says that a stream has begun, on a line of its own. The line comes before
// the block that the stream gets when it ends. A HEAD request sends no chunk,
// and it gets the block alone.
func TestStreamOpenLineInVerbose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		s := newTestServer(t, "stream.jsonnet", Options{Log: LogVerbose, ErrOut: &buf})
		do(t, s, "GET", "/paced", "")
		do(t, s, "HEAD", "/paced", "")
		out := buf.String()
		line := "* stream open: GET /paced 200, 3 chunks declared\n"
		if strings.Count(out, "* stream open:") != 1 || !strings.HasPrefix(out, line) {
			t.Errorf("-v printed:\n%s\nwant it to start with %q, and no such line for HEAD", out, line)
		}
	})
}

// A HEAD request gets the status and headers of a stream at once. It does not
// wait for chunks that would never reach it.
func TestStreamHeadDoesNotWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newTestServer(t, "stream.jsonnet", Options{})
		start := time.Now()
		w := do(t, s, "HEAD", "/paced?ms=1000", "")
		if took := time.Since(start); w.Code != http.StatusOK || took != 0 || w.Body.Len() != 0 {
			t.Errorf("HEAD = %d with %d bytes after %s, want 200, no bytes and no wait", w.Code, w.Body.Len(), took)
		}
	})
}

// The write of a stream is applied as the write of a body is: before the
// response is sent.
func TestStreamCommitsItsWrite(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, "stream.jsonnet", Options{})
	if w := do(t, s, "POST", "/write", ""); w.Code != http.StatusOK || w.Body.String() != "ok" {
		t.Fatalf("POST /write = %d %q", w.Code, w.Body.String())
	}
	w := do(t, s, "GET", "/_liar/store", "")
	if got, want := testutil.CanonicalJSON(t, w.Body.Bytes()), `{"notes":{"n1":{"said":"ok"}}}`; got != want {
		t.Errorf("store = %s, want %s", got, want)
	}
}

// An edit while a stream is open does not touch the stream. The stream finishes
// as the router that answered it declared it. The next request gets the edit.
func TestStreamOutlivesAReload(t *testing.T) {
	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	route := func(word string) string {
		return `{ '/s': { GET: { headers: { 'Content-Type': 'text/plain' }, stream: [{ data: '` + word + `-1' }, { data: '` + word + `-2', delay: 200 }] } } }`
	}
	testutil.WriteFile(t, router, route("old"))
	s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, Log: LogQuiet, ErrOut: &bytes.Buffer{}})
	if err := s.LoadError(); err != nil {
		t.Fatal(err)
	}

	w := newTimedWriter()
	done := make(chan struct{})
	go func() {
		s.ServeHTTP(w, httptest.NewRequest("GET", "/s", nil))
		close(done)
	}()
	// A chunk may arrive in more than one write, so the test joins the bytes.
	testutil.WaitFor(t, func() bool {
		writes, _ := w.snapshot()
		var got strings.Builder
		for _, wr := range writes {
			got.WriteString(wr.bytes)
		}
		return got.String() == "old-1"
	}, 5*time.Second, func() string { return "the first chunk was never written" })

	writeFileAtomically(t, router, route("new"))
	testutil.WaitFor(t, func() bool { return do(t, s, "GET", "/s", "").Body.String() == "new-1new-2" }, 5*time.Second,
		func() string { return "the edit never reached a new request" })

	<-done
	if got := w.Body.String(); got != "old-1old-2" {
		t.Errorf("the open stream wrote %q, want old-1old-2: the router that answered it finishes it", got)
	}
}

// -v and the tap, which is the source of the MCP log tool, report a stream in
// the same way. They report how many chunks of how many were written, and the
// first and last chunk written. Each of those is cut at bodyLimit and reported
// with its true size. The body itself is cut there, so it may not reach the
// end.
func TestStreamInVerboseAndTheTap(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path        string
		chunks      int
		first, last string
		firstBytes  int
		verbose     []string
	}{
		{"/paced", 3, "a", "c", 1, []string{
			"* stream: 3 of 3 chunks written\n* first chunk: a\n* last chunk: c\n",
		}},
		{"/sse", 4, "data: hello\n\n", "data: \n\n", 13, []string{
			"* stream: 4 of 4 chunks written\n* first chunk: data: hello\n* last chunk: data: \n",
		}},
		{"/big", 2, strings.Repeat("y", bodyLimit), "end", 5000, []string{
			"* stream: 2 of 2 chunks written\n",
			"* first chunk truncated: 4096 bytes shown, 904 more not shown\n* last chunk: end\n",
		}},
		{"/empty", 0, "", "", 0, []string{"* stream: 0 of 0 chunks written\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			tap := NewTap(4)
			s := newTestServer(t, "stream.jsonnet", Options{Log: LogVerbose, ErrOut: &stderr, Tap: tap})
			do(t, s, "GET", tt.path, "")

			entries, _, _ := tap.Since(0)
			want := TapStream{Chunks: tt.chunks, Written: tt.chunks, First: tt.first, FirstBytes: tt.firstBytes, Last: tt.last, LastBytes: len(tt.last)}
			if len(entries) != 1 || entries[0].Stream == nil || *entries[0].Stream != want {
				t.Fatalf("tap stream = %+v, want %+v", entries[0].Stream, want)
			}
			for _, w := range tt.verbose {
				if !strings.Contains(stderr.String(), w) {
					t.Errorf("-v block:\n%s\nwant it to contain:\n%s", stderr.String(), w)
				}
			}
		})
	}
}

// A body is not a stream, and neither -v nor the tap says that it is.
func TestABodyIsNotAStream(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	tap := NewTap(1)
	s := newTestServer(t, "envelope.jsonnet", Options{Log: LogVerbose, ErrOut: &stderr, Tap: tap})
	do(t, s, "GET", "/static", "")
	if entries, _, _ := tap.Since(0); entries[0].Stream != nil {
		t.Errorf("tap stream = %+v, want none", entries[0].Stream)
	}
	if strings.Contains(stderr.String(), "* stream:") {
		t.Errorf("-v block reports a stream for a body:\n%s", stderr.String())
	}
}
