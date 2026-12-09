package server

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
)

// newUpstreamTransport returns the transport that every proxied request uses.
// There is one per server, so connections to an upstream are reused across
// requests. The proxy argument chooses the outbound proxy, if any.
//
// The transport does not verify the certificate of the upstream. A proxy route
// names a server that the developer runs, such as the dev server of a front
// end. Such servers mostly use https with a self-signed certificate (Vite's
// basicSsl), or with a certificate that no client would trust. Verifying would
// turn that common case into a 502, and the router file could not change it.
// The price is that a man in the middle on the network to the upstream goes
// unnoticed. So a proxy route is not for real credentials over a network that
// you do not trust.
func newUpstreamTransport(proxy func(*http.Request) (*url.URL, error)) http.RoundTripper {
	// A clone keeps the timeout defaults that a hand-built Transport would
	// lose. If a program replaced DefaultTransport, the type assertion would
	// fail. That is the fault of the program, not of a request, so it fails
	// every run at once, when the server is built.
	t := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // built with the server, not in a request
	t.Proxy = proxy
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // deliberate, see the comment above
	return t
}

// outboundProxy returns the proxy for a request that liar makes on its own, or
// nil for no proxy. It returns the proxy that Options.Proxy chooses, or the
// proxy from the environment. A loopback address or a localhost name always
// goes direct.
//
// The rule of Go already skips loopback and "localhost". But it sends a name
// under .localhost through the proxy, and a proxy on another machine would
// resolve that name to its own machine, or not at all. The rejected
// alternative is to follow Go here. A send that --send-to allows as loopback
// would then leave the machine.
func (s *Server) outboundProxy(r *http.Request) (*url.URL, error) {
	if s.opts.Proxy != nil && !isLoopbackHost(r.URL.Hostname()) {
		return s.opts.Proxy(r)
	}
	return EnvironmentProxy(r)
}

// EnvironmentProxy returns the proxy that HTTP_PROXY, HTTPS_PROXY and NO_PROXY
// name for r, or nil for no proxy. A loopback address or a localhost name
// always goes direct. Every connection that liar opens on its own follows this
// rule: a proxy route, a send, and the fetch of the spec for liar import.
func EnvironmentProxy(r *http.Request) (*url.URL, error) {
	if isLoopbackHost(r.URL.Hostname()) {
		return nil, nil
	}
	return http.ProxyFromEnvironment(r)
}

// via returns the host:port of the proxy that a request to u goes through. It
// returns "" if the request goes direct. The value appears in -v output, in the
// tap and in a 502. If Go cannot read the proxy setting, via also returns "",
// and the error of the request then says why.
func (s *Server) via(u *url.URL) string {
	p, err := s.outboundProxy(&http.Request{URL: u})
	if err != nil || p == nil {
		return ""
	}
	return p.Host
}

// isLoopbackHost reports whether host is a loopback address or a localhost
// name (RFC 6761). The host is in the form that url.URL.Hostname returns.
func isLoopbackHost(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return isLocalhostName(host)
}

// isLocalhostName reports whether host is localhost or a name under it.
func isLocalhostName(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost")
}

// proxy forwards r to target, the proxy URL of a route, and writes the answer
// of the upstream back. The path and query of the request are appended to those
// of target, so one proxy route can stand in for a whole tree (/{rest...}). The
// Host header becomes that of the upstream, so the host check of a dev server
// accepts the request.
//
// stream is true when nothing has read the body of r (it streams). The body
// then goes to the upstream as it arrives, and -v and the tap keep what passed.
func (s *Server) proxy(w http.ResponseWriter, r *http.Request, route string, target *url.URL, stream bool) {
	if c := captureOf(r.Context()); stream && c != nil && r.Body != nil {
		body := &streamedBody{ReadCloser: r.Body, capture: c}
		c.RequestBodyRead = true
		r.Body = body
		defer body.finish(r.ContentLength)
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
		},
		Transport: s.upstream,
		ModifyResponse: func(resp *http.Response) error {
			if s.opts.CORS {
				// liar has already decided the CORS headers for this origin,
				// and written them or none. A second Access-Control-Allow-Origin
				// makes a browser refuse the response outright, and the
				// upstream's own would let an origin liar does not answer read
				// the upstream through the mock.
				for k := range resp.Header {
					if strings.HasPrefix(k, "Access-Control-") {
						delete(resp.Header, k)
					}
				}
			}
			// The bytes come from the upstream, not from the router file. So
			// the response gets the same mark as every other response that liar
			// did not build from an envelope.
			tagProxied.set(resp.Header)
			if loc := resp.Header.Get("Location"); loc != "" {
				resp.Header.Set("Location", clientLocation(loc, target, r))
			}
			if u, ok := w.(upgradeRecorder); ok && resp.StatusCode == http.StatusSwitchingProtocols {
				u.recordUpgrade(resp.Header)
			}
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
			if req.Context().Err() != nil {
				return // the client went away, so there is nothing to write to
			}
			s.respondError(rw, req, "", &proxyError{route: route, target: target, via: s.via(target), err: err})
		},
	}
	rp.ServeHTTP(w, r)
}

// clientLocation returns the Location of an upstream in the form that the
// client should follow. A redirect to the origin of the upstream would take
// the client away from the mock. So clientLocation swaps that origin for the
// one that the client used. Any other Location, relative or on another host,
// passes through unchanged.
//
// Only the origin changes, never the path. A route can map /{rest...} or
// /api/{rest...} onto the root of the upstream or a prefix of it. In general
// the path on the upstream cannot be mapped back to the route that would
// forward it.
func clientLocation(loc string, upstream *url.URL, r *http.Request) string {
	u, err := url.Parse(loc)
	if err != nil || !u.IsAbs() || r.Host == "" || !sameOrigin(u, upstream) {
		return loc
	}
	u.Scheme = requestScheme(r)
	u.Host = r.Host
	return u.String()
}

// sameOrigin reports whether a and b have the same scheme, host and port. A
// missing port means the default port of the scheme, so http://up and
// http://up:80 are one origin.
func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		originPort(a) == originPort(b)
}

func originPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// streamedBody wraps a request body on its way to the upstream and records it
// as it passes. It keeps the first bodyLimit bytes and counts the rest. The
// transport may keep reading the body after the upstream has answered and the
// proxy has returned. So streamedBody records under mu, and only until finish.
type streamedBody struct {
	io.ReadCloser
	capture *Capture

	mu       sync.Mutex
	n        int64
	eof      bool
	finished bool
}

func (b *streamedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.finished {
		b.n += int64(n)
		b.capture.appendRequestBody(p[:n])
		b.eof = errors.Is(err, io.EOF)
	}
	return n, err
}

// finish ends the recording. If the upstream did not read the body to its end,
// finish marks the body as longer than the count. Nothing reads on to find out
// how much longer, because the client may still be sending and the answer has
// gone. If the count already reached Content-Length, the body was whole.
func (b *streamedBody) finish(contentLength int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finished = true
	if !b.eof && (contentLength < 0 || b.n < contentLength) {
		b.capture.RequestPastLimit = true
	}
}
