package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// stdioTransport returns liar mcp's transport over in and out. It speaks
// newline-delimited JSON-RPC, as the SDK's own StdioTransport does. The end of
// in reaches the SDK only after every call read before it has been answered on
// out.
//
// The SDK ends a session as soon as its reader sees EOF. It cancels the calls
// still in flight and refuses to write their answers. So a client that writes
// its requests and then closes stdin, as in `printf … | liar mcp`, gets nothing
// back. A client is allowed to do that, and the answers are owed all the same.
//
// The transport wraps the bytes and not the SDK's Connection. The SDK's stdio
// connection learns the negotiated protocol version through an unexported
// method, and a wrapper around the Connection would hide that method.
func stdioTransport(in io.Reader, out io.Writer) mcp.Transport {
	t := &calls{pending: map[string]bool{}, early: map[string]bool{}, wake: make(chan struct{}, 1), closed: make(chan struct{})}
	return &mcp.IOTransport{Reader: &callReader{r: in, calls: t}, Writer: &answerWriter{w: out, calls: t}}
}

// calls tracks the ids of the calls that the client sent and that have not been
// answered.
type calls struct {
	mu      sync.Mutex
	pending map[string]bool
	// early holds the ids that were answered before their call was recorded.
	// The SDK decodes a call as soon as it reads the closing brace. So a last
	// line with no newline can be answered before the next Read finds the end
	// and records the line. Holding such a line back from the SDK until the end
	// would keep the order. But a client that writes its last call without a
	// newline and waits with stdin open would then never get the answer. A
	// client may not use an id twice in a session, so an id here is matched by
	// its call or by none.
	early map[string]bool
	// wake is signalled whenever an answer is written. closed is closed when
	// the SDK closes the connection, and that also ends any wait for answers.
	wake      chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
}

// message holds what a JSON-RPC line says about the calls in flight. A call has
// an id and a method. An answer has an id and no method. A cancellation names
// the call it cancels, and that call then gets no answer.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		RequestID json.RawMessage `json:"requestId"`
	} `json:"params"`
}

// see records one line that was read from or written to the client. A batch is
// an array of messages, and anything else is one message. A line that does not
// parse is left to the SDK to answer or not, and it changes nothing here.
func (c *calls) see(line []byte, written bool) {
	line = bytes.TrimSpace(line)
	var msgs []message
	if len(line) > 0 && line[0] == '[' {
		if json.Unmarshal(line, &msgs) != nil {
			return
		}
	} else {
		var m message
		if json.Unmarshal(line, &m) != nil {
			return
		}
		msgs = []message{m}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		id := idKey(m.ID)
		switch {
		case written && m.Method == "" && id != "" && c.pending[id]:
			delete(c.pending, id)
		case written && m.Method == "" && id != "":
			c.early[id] = true
		case !written && m.Method == "notifications/cancelled":
			delete(c.pending, idKey(m.Params.RequestID))
		case !written && m.Method != "" && id != "" && c.early[id]:
			delete(c.early, id)
		case !written && m.Method != "" && id != "":
			c.pending[id] = true
		}
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// idKey returns an id as one string, whichever way it was written, such as 1 or
// 1.0. It returns "" for a missing or null id.
func idKey(raw json.RawMessage) string {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil || v == nil {
		return ""
	}
	return fmt.Sprintf("%T:%v", v, v)
}

// answered blocks until no call is pending or the connection is closed.
func (c *calls) answered() {
	for {
		c.mu.Lock()
		n := len(c.pending)
		c.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-c.wake:
		case <-c.closed:
			return
		}
	}
}

// callReader reads the client's input and passes it to the SDK as it arrives,
// line by line. It holds back the end of the input until every call in it is
// answered.
type callReader struct {
	r     io.Reader
	calls *calls
	// line holds the part of the current line that has been read so far.
	line []byte
}

func (r *callReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.line = append(r.line, p[:n]...)
	for {
		i := bytes.IndexByte(r.line, '\n')
		if i < 0 {
			break
		}
		r.calls.see(r.line[:i], false)
		r.line = r.line[i+1:]
	}
	if !errors.Is(err, io.EOF) {
		return n, err
	}
	if n > 0 {
		// Return the bytes first. The next Read finds the end again.
		return n, nil
	}
	if len(r.line) > 0 {
		r.calls.see(r.line, false)
		r.line = nil
	}
	r.calls.answered()
	return 0, io.EOF
}

func (r *callReader) Close() error {
	r.calls.closeOnce.Do(func() { close(r.calls.closed) })
	if c, ok := r.r.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

// answerWriter writes the output to the client. The SDK writes one message per
// Write, and an answer counts as answered once it is written.
type answerWriter struct {
	w     io.Writer
	calls *calls
}

func (w *answerWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	if err == nil {
		for line := range bytes.Lines(p) {
			w.calls.see(line, true)
		}
	}
	return n, err
}

// Close leaves the writer open. The writer is stdout, which the process still
// writes its exit through. The SDK's StdioTransport also leaves it open.
func (w *answerWriter) Close() error { return nil }
