package server

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// bodyLimit is the most bytes of a request or response body that -v prints and
// the tap keeps. Without a limit, a route over a large dataset would flood the
// terminal and the log. It is not a flag, because nobody making a mock needs to
// choose it. Headers are printed whole, with no list to redact. -v's help says
// so, and the mock is a development server bound to loopback.
const bodyLimit = 4096

// traceLimit is the most std.trace output that the tap keeps. -v prints the
// whole trace. The limit is larger than bodyLimit, because a trace is written
// to be read, and an agent over MCP has no -v to read the rest in. At TapSize
// entries, it still bounds the tap's traces at 12.5 MiB.
const traceLimit = 64 << 10

// Capture holds everything -v reports about one request, and everything the
// tap keeps of the same request for MCP's log. It is populated whenever either
// is on: LogVerbose for -v and Options.Tap for the tap. A nil *Capture means
// "not capturing", and every write site checks for it. Bodies are kept up to
// bodyLimit bytes. The rest are counted and not stored.
type Capture struct {
	RequestBody     []byte
	RequestBodyRead bool // false when the server answered without reading the body
	RequestDropped  int  // bytes past the limit, counted and not stored
	// RequestPastLimit is set when the body went on past where liar stopped
	// reading it. That point is MaxBody, or where an upstream that the body was
	// streamed to stopped. The body is then longer than RequestBody and
	// RequestDropped together, and how much longer is not known.
	RequestPastLimit bool

	ResponseHeaders http.Header
	ResponseBody    []byte
	ResponseDropped int

	Trace []byte

	// Stream is set when the response was a stream, and nil otherwise.
	Stream *streamCapture

	// Hint is what liar adds after a config error that it answered. It is the
	// line that -v prints after that error on stderr (eval.HintOf). It is ""
	// when there is none.
	Hint string

	// OnError is why the router's onError:: did not shape this answer, so that
	// liar's own body was served. It is "" when onError:: did shape the answer,
	// or when the router has none.
	OnError string

	// MatchedPattern and MatchedParams describe the route that table.Lookup
	// found. match sets them right after the lookup succeeds, even for a 405,
	// where a pattern matched but the method did not. They are empty when
	// nothing matched (404), or when the request was answered before a lookup
	// ran at all.
	MatchedPattern string
	MatchedParams  map[string]string
}

// recordRequestBody stores up to bodyLimit bytes of the raw request body and
// counts the rest. raw is the bytes as the client sent them, before any JSON
// parse. It is read up to one byte past maxBody (zero means no limit).
func (c *Capture) recordRequestBody(raw []byte, maxBody int64) {
	c.RequestBodyRead = true
	if maxBody > 0 && int64(len(raw)) > maxBody {
		// The byte past the limit only shows that there is more. Counting it
		// would claim a size the body does not have.
		raw, c.RequestPastLimit = raw[:maxBody], true
	}
	if len(raw) > bodyLimit {
		c.RequestBody = raw[:bodyLimit]
		c.RequestDropped = len(raw) - bodyLimit
		return
	}
	c.RequestBody = raw
}

// readRequestBody reads src to its end. src stops one byte past maxBody (zero
// means no limit). It stores up to bodyLimit bytes and counts the rest without
// holding them. It is for a body that is only shown and never parsed. A read
// error, such as a client that went away mid-body, keeps what arrived. A
// partial body has nothing downstream to mislead.
func (c *Capture) readRequestBody(src io.Reader, maxBody int64) {
	head, _ := io.ReadAll(io.LimitReader(src, bodyLimit))
	rest, _ := io.Copy(io.Discard, src)
	c.RequestBodyRead = true
	if total := int64(len(head)) + rest; maxBody > 0 && total > maxBody {
		c.RequestPastLimit = true
		if int64(len(head)) > maxBody {
			head = head[:maxBody]
		}
		rest = maxBody - int64(len(head))
	}
	c.RequestBody = head
	c.RequestDropped = int(rest)
}

// appendRequestBody accumulates a request body that is read a piece at a time,
// as one streamed to an upstream is. It caps and counts the body as
// recordRequestBody does.
func (c *Capture) appendRequestBody(b []byte) {
	room := max(bodyLimit-len(c.RequestBody), 0)
	kept := min(room, len(b))
	c.RequestBody = append(c.RequestBody, b[:kept]...)
	c.RequestDropped += len(b) - kept
}

// appendResponseBody accumulates the response body across the Write calls that
// the response makes, of which there may be several. It caps the body the same
// way.
func (c *Capture) appendResponseBody(b []byte) {
	room := bodyLimit - len(c.ResponseBody)
	if room <= 0 {
		c.ResponseDropped += len(b)
		return
	}
	if len(b) > room {
		c.ResponseBody = append(c.ResponseBody, b[:room]...)
		c.ResponseDropped += len(b) - room
		return
	}
	c.ResponseBody = append(c.ResponseBody, b...)
}

// verbose returns the -v block for one exchange. It is formatted like a curl -v
// transcript with the arrows inverted. liar is the server, so what curl marks
// '>' (sent) liar receives ('<'), and what curl marks '<' (received) liar
// sends ('>'). '*' is liar's own remark, as in curl. It marks the opener line,
// the not-read and truncation notes, and the trace. Bodies print raw and
// unprefixed after their blank separator, as curl -v does, so a body can be
// piped straight into jq. The block is one string, so it is written under one
// lock, and blocks from concurrent requests never interleave.
func (x exchange) verbose() string {
	c := x.capture
	var b strings.Builder

	b.WriteString("* ")
	b.WriteString(x.summary())
	b.WriteByte('\n')

	fmt.Fprintf(&b, "< %s %s %s\n", x.method, x.target, x.proto)
	writeHeaderLines(&b, "<", x.requestHeaders)
	b.WriteString("<\n")
	if c.RequestBodyRead {
		writeBodyLines(&b, "request body", c.RequestBody, c.RequestDropped, c.RequestPastLimit)
	} else {
		b.WriteString("* request body not read\n")
	}

	if x.status == 0 {
		b.WriteString("* no response written: the client went away\n")
	} else {
		fmt.Fprintf(&b, "> %s %d %s\n", x.proto, x.status, http.StatusText(x.status))
		writeHeaderLines(&b, ">", c.ResponseHeaders)
		b.WriteString(">\n")
		writeBodyLines(&b, "response body", c.ResponseBody, c.ResponseDropped, false)
	}
	if c.Stream != nil {
		writeStreamLines(&b, c.Stream)
	}

	if len(c.Trace) > 0 {
		writePrefixed(&b, "* trace: ", c.Trace)
	}
	if c.OnError != "" {
		b.WriteString("* onError:: failed, so liar answered with its own body:\n")
		writePrefixed(&b, "* onError:: ", []byte(c.OnError))
	}
	return b.String()
}

// writeHeaderLines prints a header set sorted by name, with every value on its
// own line. Each line has a prefix, like curl's own header lines
// ("< Name: value"). Values are verbatim, Authorization included. This is a
// development mock on loopback by default, and a redaction list is a
// maintenance burden that -v's own help text handles with a sentence instead.
// An empty set prints nothing. The bare separator line above it, plus a
// Content-Length header if one was sent, already says "no body", as curl's own
// transcript does.
func writeHeaderLines(b *strings.Builder, prefix string, h http.Header) {
	names := make([]string, 0, len(h))
	for name := range h {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, v := range h[name] {
			fmt.Fprintf(b, "%s %s: %s\n", prefix, name, v)
		}
	}
}

// writeBodyLines writes body verbatim and unprefixed, exactly as curl -v does.
// curl marks headers with '<' and '>' but dumps the body raw. Unlike curl,
// everything here (headers and body alike) lands on one stream. Keeping the
// body unprefixed lets a reader slice the body out of a shown block and pipe
// it straight into jq, without stripping a marker off every line first. The
// output ends with a '*' truncation note if the cap dropped any bytes, or if
// the body went on past where the read stops (pastLimit). An empty,
// untruncated body prints nothing, for the same reason as in writeHeaderLines.
func writeBodyLines(b *strings.Builder, label string, body []byte, dropped int, pastLimit bool) {
	if len(body) > 0 {
		_, _ = b.Write(body)
		if body[len(body)-1] != '\n' {
			b.WriteByte('\n')
		}
	}
	switch {
	case pastLimit:
		fmt.Fprintf(b, "* %s truncated: %d bytes shown of more than %d; the rest was not read\n", label, len(body), len(body)+dropped)
	case dropped > 0:
		fmt.Fprintf(b, "* %s truncated: %d bytes shown, %d more not shown\n", label, len(body), dropped)
	}
}

// writeStreamLines writes what -v adds for a stream after its body. The body is
// cut at bodyLimit, so it may not reach the end of the stream. The lines say
// how many of the declared chunks were written, and show the first and last
// chunk written. Each line is marked as liar's remark, because a chunk is
// shown here a second time and is not the body.
func writeStreamLines(b *strings.Builder, st *streamCapture) {
	fmt.Fprintf(b, "* stream: %d of %d chunks written\n", st.Written, st.Declared)
	if st.Written == 0 {
		return
	}
	for _, c := range []struct {
		name  string
		shown []byte
		size  int
	}{{"first", st.First, st.FirstBytes}, {"last", st.Last, st.LastBytes}} {
		writePrefixed(b, "* "+c.name+" chunk: ", c.shown)
		if len(c.shown) < c.size {
			fmt.Fprintf(b, "* %s chunk truncated: %d bytes shown, %d more not shown\n", c.name, len(c.shown), c.size-len(c.shown))
		}
	}
}

// writePrefixed writes s one line at a time, with prefix before each line. It
// is used for the trace, whose lines get a "* trace: " marker. Trace text is
// not a payload that anyone pipes elsewhere, unlike a body.
func writePrefixed(b *strings.Builder, prefix string, s []byte) {
	for line := range strings.SplitSeq(strings.TrimRight(string(s), "\n"), "\n") {
		b.WriteString(prefix)
		b.WriteString(line)
		b.WriteByte('\n')
	}
}

// requestHeaders returns r's headers as the client sent them. Host is
// server-side metadata, because net/http moves it from r.Header into r.Host.
// But curl prints it as a request header, so -v and the tap put it back.
func requestHeaders(r *http.Request) http.Header {
	h := r.Header.Clone()
	if r.Host != "" {
		h.Set("Host", r.Host)
	}
	return h
}
