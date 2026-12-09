package server

import (
	"context"
	"net/http"
	"time"
)

// captureKey is the context key under which observe hands a request's capture
// down to the stages that fill it: the body read, the matched route and the
// trace.
type captureKey struct{}

// captureOf returns the capture that observe made for the request that ctx
// belongs to. It returns nil when neither -v nor the tap is on, because nothing
// is recorded then.
func captureOf(ctx context.Context) *Capture {
	c, _ := ctx.Value(captureKey{}).(*Capture)
	return c
}

// observe times each request and reports how it was answered. The reports are
// the summary line, the block for -v and the tap entry. Each is a view of one
// exchange. observe makes a capture only when -v or the tap will read it.
// Without a capture, the recorder keeps only the status and the marker, and the
// request is not copied to carry a context value.
func (s *Server) observe(next http.Handler) http.Handler {
	capturing := s.opts.Log == LogVerbose || s.tap != nil
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		if capturing {
			rec.capture = &Capture{}
			r = r.WithContext(context.WithValue(r.Context(), captureKey{}, rec.capture))
		}
		next.ServeHTTP(rec, r)
		seq := s.report(r, rec, start, time.Since(start))
		if len(rec.sends) > 0 {
			// This runs after the report. The request's line then comes before
			// the line of anything its route sent, and its Seq exists for those
			// lines to point back to.
			s.dispatch(rec.sendsBy, seq, rec.sends)
		}
	})
}

// exchange is one request and its answer. It holds the facts that every report
// of the exchange shares, derived once. It is built after the handler has
// returned, so the capture, including the trace, is complete.
type exchange struct {
	start time.Time
	// elapsed is rounded to the microsecond, which is how every view prints it.
	elapsed time.Duration

	method, target, proto string

	// status 0 means the client went away before anything was written. marker
	// is the Liar value. It is empty for a response that the router file
	// produced.
	status int
	marker string

	// capture is nil unless -v or the tap is on. requestHeaders is nil in the
	// same cases.
	capture        *Capture
	requestHeaders http.Header
}

// report writes the views of one exchange that are on, and returns the Seq
// that the tap gave it. It returns 0 without a tap. A quiet server with no tap
// has no views and builds nothing.
func (s *Server) report(r *http.Request, rec *recorder, start time.Time, elapsed time.Duration) uint64 {
	if s.opts.Log == LogQuiet && s.tap == nil {
		return 0
	}
	x := exchange{
		start:   start,
		elapsed: elapsed.Round(time.Microsecond),
		method:  r.Method,
		target:  r.URL.RequestURI(),
		proto:   r.Proto,
		status:  rec.status,
		marker:  rec.tag,
		capture: rec.capture,
	}
	if x.capture != nil {
		x.requestHeaders = requestHeaders(r)
	}
	var seq uint64
	if s.tap != nil {
		var openID uint64
		if x.capture.Stream != nil {
			openID = x.capture.Stream.openID
		}
		seq = s.tap.record(x.tapEntry(), openID)
	}
	switch s.opts.Log {
	case LogVerbose:
		s.writeLog(x.verbose())
	case LogSummary:
		s.writeLog(x.summary() + "\n")
	}
	return seq
}

// writeLog writes one finished report, either a line or a whole -v block,
// under one lock. Reports from concurrent requests then never interleave.
func (s *Server) writeLog(text string) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	_, _ = s.errOut.Write([]byte(text))
}
