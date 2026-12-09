package server

import "net/http"

// recorder captures the status code for the request log. It records and does
// not intercept: every write still goes straight to the wrapped writer.
//
// capture is nil unless -v or the tap wants one. If it is set, recorder also
// copies the response headers into it, when they are committed. It also copies
// the response body into it, across every Write. Capturing here and not at the
// render site makes the 404, 405, 413, the verbatim 500 and the CORS headers
// all visible. render never sees those.
type recorder struct {
	http.ResponseWriter
	status  int
	tag     string
	capture *Capture

	// sends is what the `send` of the route asks for. queueSends sets it after
	// the response is written. sendsBy is the route, such as "POST /jobs".
	// observe dispatches the requests after the request is reported.
	sends   []outbound
	sendsBy string
}

// queueSends hands sends, which route declared, to the recorder beneath w. The
// requests then go after the request is reported. A recorder is always there,
// because observe wraps every request that a Server answers before any
// middleware does.
func queueSends(w http.ResponseWriter, route string, sends []outbound) {
	if len(sends) == 0 {
		return
	}
	for {
		if rec, ok := w.(*recorder); ok {
			rec.sends, rec.sendsBy = sends, route
			return
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		w = u.Unwrap()
	}
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
		r.tag = r.Header().Get(LiarHeader)
		r.snapshotResponse()
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
		r.tag = r.Header().Get(LiarHeader)
		r.snapshotResponse()
	}
	if r.capture != nil {
		r.capture.appendResponseBody(b)
	}
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the connection beneath. A proxied
// WebSocket upgrade hijacks that connection, and a proxied event stream flushes
// it.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// upgradeRecorder is the recorder as the proxy reaches it, through the
// middleware between them. The proxy uses it to record a 101 that it never
// sees written.
type upgradeRecorder interface {
	recordUpgrade(upstream http.Header)
}

// recordUpgrade records a proxied 101. The switch of the upstream is written to
// the hijacked connection directly and never through WriteHeader. Without
// recordUpgrade, the log would report the client as gone.
func (r *recorder) recordUpgrade(upstream http.Header) {
	if r.status != 0 {
		return
	}
	r.status = http.StatusSwitchingProtocols
	r.tag = upstream.Get(LiarHeader)
	if r.capture != nil {
		headers := r.Header().Clone()
		for k, v := range upstream {
			headers[k] = append(headers[k], v...)
		}
		r.capture.ResponseHeaders = headers
	}
}

func (r *recorder) snapshotResponse() {
	if r.capture == nil {
		return
	}
	r.capture.ResponseHeaders = r.Header().Clone()
}
