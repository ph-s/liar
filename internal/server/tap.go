package server

import (
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"
)

// TapSize is how many requests the tap keeps. It is a constant, not a flag,
// because a mock has no decision to make about how far back an agent reads.
const TapSize = 200

// pathLimit is the most bytes of a request target that the tap keeps. headersLimit is the most
// bytes of request headers it keeps, a name and a value counted each time, and headerValueLimit
// the most of one value. TapEntry.cut explains the three.
const (
	pathLimit        = 8 << 10
	headersLimit     = 16 << 10
	headerValueLimit = bodyLimit
)

// TapEntry is one request that the mock answered. It holds the exchange that
// -v prints, in the JSON form that the log tool of `liar mcp` returns. Its
// bodies are strings copied out of the capture, so an entry never keeps the
// whole read buffer of a request alive. An entry is immutable once recorded,
// and readers share its maps.
type TapEntry struct {
	Seq    uint64    `json:"seq"`
	Time   time.Time `json:"time"`
	Method string    `json:"method"`
	Path   string    `json:"path"` // the request target as sent: path plus "?query"; cut at pathLimit
	// PathTruncated is set if Path was cut. Its length was past pathLimit.
	PathTruncated bool   `json:"pathTruncated,omitempty"`
	Proto         string `json:"proto"` // the protocol of the request, which -v prints on both the request line and the status line
	// DurationMs has microsecond precision, rounded as the summary line of -v
	// rounds it.
	DurationMs float64 `json:"durationMs"`

	Request TapRequest `json:"request"`

	// Matched is the route that the path matched, even if the method did not
	// match (a 405). It is nil if no route matched.
	Matched *Matched `json:"matched"`
	// Status 0 means that the client went away before liar wrote anything.
	Status        int         `json:"status"`
	Headers       http.Header `json:"headers"`
	Body          string      `json:"body"`
	BodyBytes     int         `json:"bodyBytes"` // the true size; Body is shorter if it was cut
	BodyTruncated bool        `json:"bodyTruncated"`
	// Marker is the Liar tag. It is empty for a response that the router file
	// produced.
	Marker string `json:"marker,omitempty"`
	// Trace is the std.trace output, cut at traceLimit. -v prints it whole.
	// TraceBytes is the true size of the trace, as BodyBytes is for the body.
	Trace          string `json:"trace,omitempty"`
	TraceBytes     int    `json:"traceBytes,omitempty"`
	TraceTruncated bool   `json:"traceTruncated,omitempty"`
	// Hint is the line that liar prints after the config error that this 500
	// carries, without its "liar: hint: " prefix. liar prints it on stderr, so
	// it also appears in -v. The body is the error alone.
	Hint string `json:"hint,omitempty"`
	// OnError says why the onError:: of the router did not shape this answer.
	// The answer is then one that liar built itself, with its own body.
	OnError string `json:"onError,omitempty"`
	// Stream is set when the route answered with a stream. Body is cut at
	// 4 KiB, so it may not reach the end of the stream.
	Stream *TapStream `json:"stream,omitempty"`
	// Sent is set on a request that liar sent because the send of a route
	// asked for it, as opposed to a request that liar received. Path is then
	// the whole URL that liar sent it to. Request is what liar sent. Status,
	// Headers and Body are what the listener answered.
	Sent *TapSent `json:"sent,omitempty"`
}

// TapSent says where a request that liar sent came from. If no answer came, it
// also says why.
type TapSent struct {
	// Route is the route whose envelope declared the send, such as "POST /jobs".
	Route string `json:"route"`
	// After is the Seq of the request whose response the send followed.
	After uint64 `json:"after"`
	// Error says why there is no answer: the delivery failed, or --send-to
	// does not allow the host. Status is then 0.
	Error string `json:"error,omitempty"`
	// Via is the host:port of the proxy that the request went through, from
	// HTTP_PROXY, HTTPS_PROXY and NO_PROXY. It is absent if the request went
	// direct.
	Via string `json:"via,omitempty"`
}

// TapStream is what the tap keeps of a stream besides its body. It holds the
// number of chunks that the route declared, and the number written before the
// stream ended or the client went away. It also holds the first and the last
// chunk written, as their bytes went out. Each is cut at 4 KiB and comes with
// its true size.
type TapStream struct {
	Chunks     int    `json:"chunks"`
	Written    int    `json:"written"`
	First      string `json:"first"`
	FirstBytes int    `json:"firstBytes"`
	Last       string `json:"last"`
	LastBytes  int    `json:"lastBytes"`
}

// TapOpen is a stream that is still being written. It is what a reader of the
// tap sees of a request that has no entry yet. An entry is recorded only when
// its response has ended, and a stream may run for hours. Every call reads it
// again. It is removed when the stream ends and its entry is recorded, under
// the same lock. So a reader sees a stream either as open or as an entry,
// never as both.
type TapOpen struct {
	Time    time.Time   `json:"time"`
	Method  string      `json:"method"`
	Path    string      `json:"path"`
	Matched *Matched    `json:"matched"`
	Status  int         `json:"status"`
	Headers http.Header `json:"headers"`
	// Stream is the progress so far: how many of the declared chunks were
	// written, and the first and the last chunk written.
	Stream TapStream `json:"stream"`
}

// TapRequest is the request half of an entry. BodyRead is false if the server
// answered without reading the body. That is not the same as a client that sent
// nothing. BodyPastLimit is set if the body went on past MaxBody, where the
// read stops. BodyBytes is then the limit, and the body is longer.
type TapRequest struct {
	Headers http.Header `json:"headers"` // includes Host, as -v prints it; kept within headersLimit
	// HeadersTruncated is set if a header value was cut, or a header left out, to keep
	// Headers within the limits.
	HeadersTruncated bool   `json:"headersTruncated,omitempty"`
	Body             string `json:"body"`
	BodyRead         bool   `json:"bodyRead"`
	BodyBytes        int    `json:"bodyBytes"`
	BodyTruncated    bool   `json:"bodyTruncated"`
	BodyPastLimit    bool   `json:"bodyPastLimit"`
}

// Matched names the route table entry that the path of a request matched.
type Matched struct {
	Pattern string            `json:"pattern"`
	Method  string            `json:"method"`
	Params  map[string]string `json:"params,omitempty"`
}

// Tap is a fixed-size ring of the last requests answered. Every request gets a
// Seq. Seq starts at 1 and is never reused. The entry with a given Seq lives
// in slot (Seq-1) % len(ring). So the newest len(ring) entries are exactly
// those with Seq in (last-len, last].
type Tap struct {
	mu   sync.Mutex
	ring []TapEntry
	last uint64
	// open holds every stream that is still being written, keyed by an id of its
	// own. The id is not a Seq. The stream gets a Seq for its entry when it
	// ends.
	open     map[uint64]*TapOpen
	lastOpen uint64
}

// NewTap returns a tap that keeps the last size requests. It keeps at least
// one.
func NewTap(size int) *Tap {
	return &Tap{ring: make([]TapEntry, max(size, 1)), open: map[uint64]*TapOpen{}}
}

// record stores e, assigns it the next Seq, and returns that Seq. If openID is
// not 0, it names the open stream that e ends. That stream stops being open in
// the same step.
func (t *Tap) record(e TapEntry, openID uint64) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last++
	e.Seq = t.last
	t.ring[(t.last-1)%uint64(len(t.ring))] = e
	delete(t.open, openID)
	return t.last
}

// opened adds o to the open streams. It returns the id that the progress and
// the end of the stream are reported under.
func (t *Tap) opened(o TapOpen) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastOpen++
	t.open[t.lastOpen] = &o
	return t.lastOpen
}

// progress records what the open stream with the given id has written so far.
func (t *Tap) progress(id uint64, st *streamCapture) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if o, ok := t.open[id]; ok {
		o.Stream = st.tap()
	}
}

// openLocked returns the streams still being written, oldest first.
func (t *Tap) openLocked() []TapOpen {
	ids := make([]uint64, 0, len(t.open))
	for id := range t.open {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	open := make([]TapOpen, 0, len(ids))
	for _, id := range ids {
		open = append(open, *t.open[id])
	}
	return open
}

// TapRead is the result of one read of the tap. It holds the entries after a
// cursor, the streams that are still open, the new cursor, and the number of
// entries that were evicted unread.
type TapRead struct {
	Entries []TapEntry
	Open    []TapOpen
	Cursor  uint64
	Dropped uint64
}

// Read returns what Since returns and the streams still being written, oldest
// first, under one lock. So a stream that ends between the two reads is in
// exactly one of them.
func (t *Tap) Read(after uint64) TapRead {
	t.mu.Lock()
	defer t.mu.Unlock()
	entries, cursor, dropped := t.sinceLocked(after)
	return TapRead{Entries: entries, Open: t.openLocked(), Cursor: cursor, Dropped: dropped}
}

// Since returns the entries with Seq greater than after, oldest first, and the
// highest Seq assigned. dropped counts the entries after the cursor of the
// caller that were evicted before the caller could read them. A cursor above
// the highest Seq can only come from before a restart, so Since reads from the
// start.
func (t *Tap) Since(after uint64) (entries []TapEntry, cursor, dropped uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sinceLocked(after)
}

func (t *Tap) sinceLocked(after uint64) (entries []TapEntry, cursor, dropped uint64) {
	size := uint64(len(t.ring))
	cursor = t.last
	if after > t.last {
		after = 0
	}
	oldest := uint64(1)
	if t.last > size {
		oldest = t.last - size + 1
	}
	from := after + 1
	if from < oldest {
		dropped = oldest - from
		from = oldest
	}
	for s := from; s <= t.last; s++ {
		entries = append(entries, t.ring[(s-1)%size])
	}
	return entries, cursor, dropped
}

// tapEntry returns the exchange in the form that the tap keeps. Bodies are as
// the capture kept them. The trace, which -v prints whole, is cut to traceLimit.
func (x exchange) tapEntry() TapEntry {
	c := x.capture
	e := TapEntry{
		Time:          x.start,
		Method:        x.method,
		Path:          x.target,
		Proto:         x.proto,
		DurationMs:    float64(x.elapsed.Microseconds()) / 1000,
		Request:       TapRequest{Headers: x.requestHeaders, BodyRead: c.RequestBodyRead},
		Status:        x.status,
		Headers:       c.ResponseHeaders,
		Body:          string(c.ResponseBody),
		BodyBytes:     len(c.ResponseBody) + c.ResponseDropped,
		BodyTruncated: c.ResponseDropped > 0,
		Marker:        x.marker,
		Trace:         string(c.Trace),
		TraceBytes:    len(c.Trace),
		Hint:          c.Hint,
		OnError:       c.OnError,
	}
	if e.Headers == nil {
		// No response was written (the client went away). The headers are
		// empty, not JSON null, so every entry has the same shape for a reader
		// to check.
		e.Headers = http.Header{}
	}
	if c.RequestBodyRead {
		e.Request.Body = string(c.RequestBody)
		e.Request.BodyBytes = len(c.RequestBody) + c.RequestDropped
		e.Request.BodyPastLimit = c.RequestPastLimit
	}
	if c.MatchedPattern != "" {
		e.Matched = &Matched{Pattern: c.MatchedPattern, Method: x.method, Params: c.MatchedParams}
	}
	if st := c.Stream; st != nil {
		ts := st.tap()
		e.Stream = &ts
	}
	return e.cut()
}

// cut returns e with both bodies at most bodyLimit bytes long and the trace at
// most traceLimit bytes long. Each still says whether it was cut. A body that
// went past MaxBody was cut too, even if the tap did not cut it. It also keeps
// the request target within pathLimit and the request headers within
// headersLimit, and marks the entry when it cuts either.
//
// The tap holds TapSize entries, and net/http lets a request carry 1 MiB of
// headers, so without a limit 200 entries hold about 200 MB, and one answer of
// the log tool carries it to an agent. The limits are those of servers a
// developer already meets: 8 KiB is the request line that nginx and Apache
// accept by default, and 16 KiB of headers is twice what they accept, so no
// request a browser or an SDK sends is cut. A value is cut at the size of a
// body, and the headers as a whole at headersLimit, because limiting each value
// alone leaves 250 headers of 4 KiB at 1 MiB. When the headers as a whole run
// over, those later in name order are left out, which is deterministic.
// Rejected: setting MaxHeaderBytes on the server, which answers 431 to a
// request that a developer sent on purpose, such as the mock of a client with
// large cookies, where this only shortens the tap's copy. Rejected too: cutting
// the entry's JSON after the fact, which keeps the memory.
func (e TapEntry) cut() TapEntry {
	clip := func(s string, limit int) string {
		if len(s) > limit {
			return s[:limit]
		}
		return s
	}
	e.Body = clip(e.Body, bodyLimit)
	e.BodyTruncated = len(e.Body) < e.BodyBytes
	e.Request.Body = clip(e.Request.Body, bodyLimit)
	e.Request.BodyTruncated = len(e.Request.Body) < e.Request.BodyBytes || e.Request.BodyPastLimit
	if t := clip(e.Trace, traceLimit); len(t) < len(e.Trace) {
		e.Trace, e.TraceTruncated = t, true
	}
	if p := clip(e.Path, pathLimit); len(p) < len(e.Path) {
		e.Path, e.PathTruncated = p, true
	}
	e.Request.Headers, e.Request.HeadersTruncated = clipHeaders(e.Request.Headers)
	return e
}

// clipHeaders returns h as the tap keeps it, and whether that is less than h. If h is within
// the limits it returns h itself. Otherwise it returns a new map and leaves h alone, because
// -v prints from the same map.
func clipHeaders(h http.Header) (http.Header, bool) {
	size, over := 0, false
	for name, values := range h {
		for _, v := range values {
			size += len(name) + min(len(v), headerValueLimit)
			over = over || len(v) > headerValueLimit
		}
	}
	if size <= headersLimit && !over {
		return h, false
	}
	out := http.Header{}
	used := 0
	for _, name := range slices.Sorted(maps.Keys(h)) {
		for _, v := range h[name] {
			v = v[:min(len(v), headerValueLimit)]
			if used+len(name)+len(v) > headersLimit {
				return out, true
			}
			out[name] = append(out[name], v)
			used += len(name) + len(v)
		}
	}
	return out, true
}
