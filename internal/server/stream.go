package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ph-s/liar/internal/jsonkind"
)

// A stream is a sequence of chunks that a route answers in place of a body.
// Liar writes and flushes each chunk in turn, after its own delay. A Jsonnet
// route evaluates to one value, so it cannot compute a stream as it goes. It
// can declare one. That is what a test against an LLM chat API, an NDJSON feed
// or a chunked text answer needs, and the bytes are the same on every run.
//
// A stream is a field of its own, `stream`. It is not `body` as an array under
// a streaming Content-Type, for three reasons. `body` keeps one meaning: the
// bytes sent in one piece. The delay of a chunk has a place to go that is not
// the content. An array body under text/plain stays the error it always was,
// and does not quietly become a stream.
//
// Every chunk is rendered before anything is written, as a body is. A bad
// chunk is then a clean 500 and not a stream cut off halfway. The VM is back
// in the pool by then. A long stream therefore holds no evaluator, is not
// evaluation, and is not bounded by --timeout. A reload while the stream is
// open does not touch it.

// frame is one rendered chunk of a stream. It holds the bytes to write and the
// time to wait before writing them.
type frame struct {
	bytes []byte
	delay time.Duration
}

// streamFormat is how a chunk is written. The Content-Type chooses it.
type streamFormat int

const (
	// rawFormat writes the data of a chunk, a string, as it is.
	rawFormat streamFormat = iota
	// sseFormat writes a chunk as a server-sent event.
	sseFormat
	// ndjsonFormat writes the data of a chunk, any JSON value, as one line.
	ndjsonFormat
)

// ndjsonTypes are the media types under which a stream writes one JSON value
// per line. None is registered. These are the names in use, and
// application/x-ndjson is the most common.
var ndjsonTypes = []string{"application/x-ndjson", "application/ndjson", "application/jsonl"}

func formatOf(contentType string) streamFormat {
	t := normalizeMediaType(contentType)
	switch {
	case t == "text/event-stream":
		return sseFormat
	case slices.Contains(ndjsonTypes, t):
		return ndjsonFormat
	default:
		return rawFormat
	}
}

// chunkFields is every key that a chunk may carry. sseOnly lists the keys that
// only an event may have. An unknown key is rejected, as it is in an envelope.
var (
	chunkFields = map[string]bool{"data": true, "delay": true, "event": true, "id": true, "retry": true, "comment": true}
	sseOnly     = []string{"event", "id", "retry", "comment"}
	// sseAlone lists the keys that a chunk of an event stream may carry in
	// place of data.
	sseAlone = []string{"comment", "retry", "id"}
)

// decodeStream reads and renders `stream`, an array of chunks. Each chunk is an
// object with `data` and an optional `delay`. Under text/event-stream it may
// also have `event`, `id`, `retry` and `comment`. A chunk is always an object
// and never a bare value, so an NDJSON line that is itself an object with a
// `delay` field is still data.
func decodeStream(route string, raw json.RawMessage, contentType string) ([]frame, error) {
	var chunks []json.RawMessage
	if err := json.Unmarshal(raw, &chunks); err != nil || chunks == nil {
		return nil, fmt.Errorf("route %s: stream must be an array of chunks { data, delay }, got %s", route, jsonkind.OfRaw(raw))
	}
	c := chunkDecoder{who: "route " + route, format: formatOf(contentType), contentType: contentType}
	// frames is not nil when empty, because an empty stream is a stream: it has
	// headers and no bytes.
	frames := make([]frame, 0, len(chunks))
	for i, rawChunk := range chunks {
		f, err := c.decode(fmt.Sprintf("stream[%d]", i), rawChunk)
		if err != nil {
			return nil, err
		}
		frames = append(frames, f)
	}
	return frames, nil
}

// chunkDecoder renders the chunks of one stream. who is the text that every
// message starts with, such as "route GET /x".
type chunkDecoder struct {
	who         string
	format      streamFormat
	contentType string
}

// checkFields returns an error for a chunk that has a key which a chunk may not
// have under this Content-Type, or that sends nothing.
func (c chunkDecoder) checkFields(at string, fields map[string]json.RawMessage) error {
	var unknown []string
	for k := range fields {
		if !chunkFields[k] || (c.format != sseFormat && slices.Contains(sseOnly, k)) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf("%s: %s has unknown field(s) %s; a chunk has data and delay, and under text/event-stream event, id, retry and comment", c.who, at, strings.Join(unknown, ", "))
	}
	if _, ok := fields["data"]; ok {
		return nil
	}
	// Under text/event-stream, a block with no data dispatches no event. It is
	// still worth sending for what else it carries. A comment is a heartbeat.
	// A retry sets how long a client waits to reconnect. An id sets the last
	// event ID that the client sends when it reconnects. An event name alone
	// is not enough. It changes nothing for the client, and it is most likely a
	// data field that was left out. The other formats have none of these
	// fields, so their chunks need data.
	for _, k := range sseAlone {
		if _, ok := fields[k]; ok {
			return nil
		}
	}
	if _, event := fields["event"]; event {
		return fmt.Errorf("%s: %s has an event and no data; an event with no data is never dispatched, so give it data", c.who, at)
	}
	return fmt.Errorf("%s: %s has no data; data is required, or under text/event-stream a comment, retry or id", c.who, at)
}

// decode renders one chunk. at is how a message names the chunk, such as
// "stream[2]".
func (c chunkDecoder) decode(at string, raw json.RawMessage) (frame, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return frame{}, fmt.Errorf("%s: %s must be an object { data, delay }, got %s", c.who, at, jsonkind.OfRaw(raw))
	}
	if err := c.checkFields(at, fields); err != nil {
		return frame{}, err
	}
	data := fields["data"]

	var f frame
	if rawDelay, ok := fields["delay"]; ok {
		d, err := decodeDelay(c.who, at+".delay", rawDelay)
		if err != nil {
			return frame{}, err
		}
		f.delay = d
	}

	var err error
	switch c.format {
	case sseFormat:
		f.bytes, err = c.sseEvent(at, fields, data)
	case ndjsonFormat:
		var buf bytes.Buffer
		if err = json.Compact(&buf, data); err != nil {
			err = fmt.Errorf("%s: encoding %s.data: %v", c.who, at, err)
		}
		buf.WriteByte('\n')
		f.bytes = buf.Bytes()
	default:
		text, ok := stringOf(data)
		if !ok {
			err = fmt.Errorf("%s: %s.data must be a string for Content-Type %s, got %s", c.who, at, c.contentType, jsonkind.OfRaw(data))
		}
		f.bytes = []byte(text)
	}
	if err != nil {
		return frame{}, err
	}
	return f, nil
}

// sseEvent returns one server-sent event. It writes these parts in order:
//   - the comment, if given, as one ": " line per line of the comment
//   - event, id and retry, if given
//   - data, if given, with one data: line per line of it. A string is written
//     as it is, and any other value as compact JSON.
//   - the blank line that ends the event
//
// A chunk with no data ends with the blank line too. A client reads that as an
// event with nothing in it. It dispatches nothing, after it takes the retry and
// id (the HTML standard, 9.2.6).
func (c chunkDecoder) sseEvent(at string, fields map[string]json.RawMessage, data json.RawMessage) ([]byte, error) {
	var b bytes.Buffer
	if raw, ok := fields["comment"]; ok {
		if err := c.sseComment(&b, at, raw); err != nil {
			return nil, err
		}
	}
	if err := c.sseFields(&b, at, fields); err != nil {
		return nil, err
	}
	if data != nil {
		if err := c.sseData(&b, at, data); err != nil {
			return nil, err
		}
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// sseComment writes a comment as one line that starts with ":" for each line
// of the comment.
func (c chunkDecoder) sseComment(b *bytes.Buffer, at string, raw json.RawMessage) error {
	comment, ok := stringOf(raw)
	if !ok {
		return fmt.Errorf("%s: %s.comment must be a string, got %s", c.who, at, jsonkind.OfRaw(raw))
	}
	for _, line := range sseLines(comment) {
		b.WriteByte(':')
		if line != "" {
			b.WriteString(" " + line)
		}
		b.WriteByte('\n')
	}
	return nil
}

// sseFields writes event, id and retry, each if given.
func (c chunkDecoder) sseFields(b *bytes.Buffer, at string, fields map[string]json.RawMessage) error {
	for _, name := range []string{"event", "id"} {
		raw, ok := fields[name]
		if !ok {
			continue
		}
		v, ok := stringOf(raw)
		if !ok {
			return fmt.Errorf("%s: %s.%s must be a string, got %s", c.who, at, name, jsonkind.OfRaw(raw))
		}
		// A line break would end the field early and start another field. A
		// NUL makes a client ignore an id (the HTML standard, 9.2.6).
		if strings.ContainsAny(v, "\r\n\x00") {
			return fmt.Errorf("%s: %s.%s must be on one line, and it holds a line break or a NUL", c.who, at, name)
		}
		fmt.Fprintf(b, "%s: %s\n", name, v)
	}
	raw, ok := fields["retry"]
	if !ok {
		return nil
	}
	n, err := wholeNumber(c.who, at+".retry", " of milliseconds", raw)
	if err != nil {
		return err
	}
	if n < 0 {
		return fmt.Errorf("%s: %s.retry %v ms must not be negative", c.who, at, n)
	}
	// The value is bounded because a float64 past the int64 range converts to
	// whatever the platform gives. The bound is what the timer of a browser
	// holds, about 24 days. An error names a number this large as a mistake, as
	// it does for an out-of-range delay. The alternative, to clamp it, would
	// hide the mistake.
	if n > maxRetry {
		return fmt.Errorf("%s: %s.retry %v ms is out of range (0-%d)", c.who, at, n, maxRetry)
	}
	fmt.Fprintf(b, "retry: %d\n", int64(n))
	return nil
}

// sseData writes data as one data: line per line of it. A string is written as
// it is, and any other value as compact JSON.
func (c chunkDecoder) sseData(b *bytes.Buffer, at string, data json.RawMessage) error {
	text, ok := stringOf(data)
	if !ok {
		var buf bytes.Buffer
		if err := json.Compact(&buf, data); err != nil {
			return fmt.Errorf("%s: encoding %s.data: %v", c.who, at, err)
		}
		text = buf.String()
	}
	for _, line := range sseLines(text) {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return nil
}

// maxRetry is the largest `retry` of an event, in milliseconds.
const maxRetry = math.MaxInt32

// stringOf returns raw as a string. The second result is false if raw is any
// other value, null included. json.Unmarshal reads a null into a string as ""
// with no error. A null in a chunk would then send nothing, when it should be
// refused or written as JSON.
func stringOf(raw json.RawMessage) (string, bool) {
	var s *string
	if json.Unmarshal(raw, &s) != nil || s == nil {
		return "", false
	}
	return *s, true
}

// sseLines splits s into the lines that an event stream reads it as. In an
// event stream, CR, LF and CRLF each end a line. If liar wrote them as they
// came, a CR would end a line inside a data: or comment line. The client would
// then read the rest as a field of its own.
func sseLines(s string) []string {
	return strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s), "\n")
}

// writeStream writes the status and headers of env and flushes them at once, so
// a client sees the response begin. It then writes each frame after its delay
// and flushes it as it is written. The stream ends early, and nothing more is
// written, if the client goes away, in a wait or in a write, or if EndWaits is
// called. A HEAD request gets the headers and no waiting, because no byte of
// the stream would reach it. whole reports whether the stream was written to
// its end.
func (s *Server) writeStream(w http.ResponseWriter, r *http.Request, env *envelope) (whole bool) {
	w.WriteHeader(env.Status)
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	capture := captureOf(r.Context())
	if capture != nil {
		capture.Stream = &streamCapture{Declared: len(env.Stream)}
	}
	if r.Method == http.MethodHead {
		return true
	}
	s.announceStream(r, env, capture)
	for _, f := range env.Stream {
		if !s.wait(w, r, f.delay) {
			return false
		}
		if !s.writeChunk(w, f.bytes, capture) {
			return false
		}
		// A failed flush is not checked. A client that went away fails the next
		// write, and a client that cannot be flushed still gets every byte.
		_ = rc.Flush()
	}
	return true
}

// writeChunk writes chunk and counts it as written, in -v and the tap. It counts
// the chunk before a client can hold all of it. A client that has a chunk and
// then reads the log therefore finds the chunk counted. It reports whether the
// write succeeded.
//
// writeChunk writes all but the last byte first. It then counts the chunk, and
// then writes the last byte. The server buffers that byte until the flush that
// follows. A chunk larger than the write buffer of the server starts to reach
// the client during its write. If writeChunk counted after one whole write,
// the client could hold the chunk before the log counts it. If it counted
// before any write, the log would show the chunk as written while a slow client
// is still receiving it. If the last byte fails, writeChunk undoes the count,
// so a chunk that did not get out is not counted.
func (s *Server) writeChunk(w http.ResponseWriter, chunk []byte, capture *Capture) bool {
	head, last := chunk[:max(len(chunk)-1, 0)], chunk[max(len(chunk)-1, 0):]
	if len(head) > 0 {
		if _, err := w.Write(head); err != nil {
			return false
		}
	}
	var before streamCapture
	if capture != nil {
		before = *capture.Stream
		capture.Stream.record(chunk)
		s.progress(capture.Stream)
	}
	if _, err := w.Write(last); err != nil {
		if capture != nil {
			*capture.Stream = before
			s.progress(capture.Stream)
		}
		return false
	}
	return true
}

// progress sets st as the progress of its open stream in the tap, if the
// stream has one.
func (s *Server) progress(st *streamCapture) {
	if st.openID != 0 {
		s.tap.progress(st.openID, st)
	}
}

// announceStream says that a stream has begun. The entry and the -v block of a
// stream only appear after it ends, so announceStream adds two things for the
// time until then. One is an open stream in the tap, which the MCP log tool
// lists. The other is a line under -v. The capture holds the id of the open
// stream, so the entry recorded at the end takes its place.
func (s *Server) announceStream(r *http.Request, env *envelope, capture *Capture) {
	if capture == nil {
		return
	}
	if s.tap != nil {
		o := TapOpen{
			Time: time.Now(), Method: r.Method, Path: r.URL.RequestURI(),
			Status: env.Status, Headers: capture.ResponseHeaders,
			Stream: capture.Stream.tap(),
		}
		if o.Headers == nil {
			o.Headers = http.Header{}
		}
		if capture.MatchedPattern != "" {
			o.Matched = &Matched{Pattern: capture.MatchedPattern, Method: r.Method, Params: capture.MatchedParams}
		}
		capture.Stream.openID = s.tap.opened(o)
	}
	if s.opts.Log == LogVerbose {
		s.writeLog(fmt.Sprintf("* stream open: %s %s %d, %d chunks declared\n", r.Method, r.URL.RequestURI(), env.Status, len(env.Stream)))
	}
}

// streamCapture is what -v and the tap keep of a stream besides its body. The
// body is cut at bodyLimit, so it may hold none of the end of a long stream.
// streamCapture holds the number of chunks declared and written, and the first
// and last chunk written. Those two are also cut at bodyLimit.
type streamCapture struct {
	// openID is the id of the stream among the open streams of the tap. It is
	// 0 if there is no tap.
	openID   uint64
	Declared int
	Written  int
	// First and Last are cut at bodyLimit. FirstBytes and LastBytes are their
	// true sizes.
	First, Last           []byte
	FirstBytes, LastBytes int
}

// tap returns s as the tap shows it. It copies the bytes out.
func (s *streamCapture) tap() TapStream {
	return TapStream{
		Chunks: s.Declared, Written: s.Written,
		First: string(s.First), FirstBytes: s.FirstBytes,
		Last: string(s.Last), LastBytes: s.LastBytes,
	}
}

func (s *streamCapture) record(chunk []byte) {
	s.Written++
	clip := chunk[:min(len(chunk), bodyLimit)]
	if s.Written == 1 {
		s.First, s.FirstBytes = clip, len(chunk)
	}
	s.Last, s.LastBytes = clip, len(chunk)
}
