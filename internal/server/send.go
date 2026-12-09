package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/ph-s/liar/internal/httpurl"
	"github.com/ph-s/liar/internal/jsonkind"
)

// outbound is one request that a route's `send` asks liar to make after the
// route's response is written. It is a webhook, or any other callback that the
// mocked API makes on its own.
type outbound struct {
	Method string
	URL    *url.URL
	Header http.Header
	// rawBody is the declared body. It is nil if the entry has no body.
	// Body is rawBody rendered by the rules a response body follows. It is
	// set after the route's own response has rendered.
	rawBody json.RawMessage
	Body    []byte
	// Delay is the wait before this request. The wait starts when the
	// previous request is answered, or when the response is written for the
	// first request.
	Delay time.Duration
}

// sendFields is every key that an entry of `send` may carry. Any other key is
// rejected, for the reason envelopeFields gives.
var sendFields = map[string]bool{"method": true, "url": true, "headers": true, "body": true, "delay": true}

// decodeSend reads `send`, a list of {method, url, headers, body, delay}.
// The url is required. The method defaults to POST, the method of a webhook.
// decodeSend checks every entry before the response is written. A mistake in
// an entry is then a 500 for the route. It is not a failed delivery that only
// the log shows.
func decodeSend(route string, raw json.RawMessage) ([]outbound, error) {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil || entries == nil {
		return nil, fmt.Errorf("route %s: send must be an array of requests {method, url, headers, body, delay}, got %s", route, jsonkind.OfRaw(raw))
	}
	out := make([]outbound, 0, len(entries))
	for i, rawEntry := range entries {
		o, err := decodeOutbound(fmt.Sprintf("route %s: send[%d]", route, i), "route "+route, fmt.Sprintf("send[%d]", i), rawEntry)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// decodeOutbound reads one entry of `send`. who names the entry in every
// message, for example "route POST /jobs: send[0]". route and field name the
// entry for decodeDelay, which writes them separately.
func decodeOutbound(who, route, field string, raw json.RawMessage) (outbound, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return outbound{}, fmt.Errorf("%s must be an object {method, url, headers, body, delay}, got %s", who, jsonkind.OfRaw(raw))
	}
	var unknown []string
	for k := range fields {
		if !sendFields[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return outbound{}, fmt.Errorf("%s: unknown field(s) %s; a request to send has only method, url, headers, body and delay", who, strings.Join(unknown, ", "))
	}

	o := outbound{Header: http.Header{}}
	var err error
	if o.Method, err = decodeSendMethod(who, fields); err != nil {
		return outbound{}, err
	}
	if o.URL, err = decodeSendURL(who, fields); err != nil {
		return outbound{}, err
	}
	if rawHeaders, ok := fields["headers"]; ok {
		if o.Header, err = decodeHeaders(who, rawHeaders); err != nil {
			return outbound{}, err
		}
	}
	if rawBody, ok := fields["body"]; ok {
		o.rawBody = rawBody
		// This is the default Content-Type of a response body, for the same
		// reason: a body is JSON unless the route says otherwise.
		if o.Header.Get("Content-Type") == "" {
			o.Header.Set("Content-Type", defaultContentType)
		}
	}
	if rawDelay, ok := fields["delay"]; ok {
		if o.Delay, err = decodeDelay(route, field+".delay", rawDelay); err != nil {
			return outbound{}, err
		}
	}
	return o, nil
}

// decodeSendMethod returns the method of an entry, or POST if the entry has
// none. The method must be a token, as RFC 9110 defines it. net/http refuses
// to send any other method.
func decodeSendMethod(who string, fields map[string]json.RawMessage) (string, error) {
	raw, ok := fields["method"]
	if !ok {
		return http.MethodPost, nil
	}
	var m string
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", fmt.Errorf("%s: method must be a string such as POST, got %s", who, jsonkind.OfRaw(raw))
	}
	notToken := func(r rune) bool {
		tchar := r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("!#$%&'*+-.^_`|~", r))
		return !tchar
	}
	if m == "" || strings.ContainsFunc(m, notToken) {
		return "", fmt.Errorf("%s: method %q is not a valid HTTP method", who, m)
	}
	return m, nil
}

// decodeSendURL returns the url of an entry. The entry must have one, and it
// must be an absolute http or https URL, as the URL of a proxy route is.
func decodeSendURL(who string, fields map[string]json.RawMessage) (*url.URL, error) {
	raw, ok := fields["url"]
	if !ok {
		return nil, fmt.Errorf("%s: url is required: where to send the request, such as http://localhost:3000/webhooks", who)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%s: url must be a string, got %s", who, jsonkind.OfRaw(raw))
	}
	target, ok := httpurl.Parse(s)
	if !ok {
		return nil, fmt.Errorf("%s: url must be an absolute http or https URL such as http://localhost:3000/webhooks, got %q", who, s)
	}
	return target, nil
}

// renderSend renders the body of each request that env sends, by the rules a
// response body follows. A JSON Content-Type gives a JSON body. Any other
// Content-Type gives a string, written as it is.
func (s *Server) renderSend(route string, env *envelope) error {
	for i := range env.Send {
		o := &env.Send[i]
		if o.rawBody == nil {
			continue
		}
		body, err := s.render(fmt.Sprintf("route %s: send[%d]", route, i), &envelope{Status: http.StatusOK, Headers: o.Header, Body: o.rawBody})
		if err != nil {
			return err
		}
		o.Body = body
	}
	return nil
}

// sendTimeout is the longest one delivery may take, from the connection to the
// last byte of the answer. It is long enough for a component under test that
// is slow to answer its webhook. It is short enough that a listener that never
// answers does not hold the queued requests behind it for ever. It is not a
// flag, because no one who mocks an API needs to choose it.
const sendTimeout = 10 * time.Second

// sendUserAgent is the User-Agent of a request that liar sends, when the route
// declares none. liar sets it instead of using the Go default, so the headers
// that -v and the tap show are the ones that went out. It has no version, so
// the request is the same bytes after an upgrade.
const sendUserAgent = "liar"

// SendPolicy says where a route's `send` may reach. Loopback is always allowed.
// Beyond loopback, the policy allows the hosts that --send-to names, or every
// host under --send-to-any.
//
// Loopback is the default, as it is for listening. A route can take a callback
// URL from a request, or from a spec copied into data. A mock that sends to the
// address of a real provider by mistake has acted outside the machine, and no
// response it serves can undo that.
type SendPolicy struct {
	// Any allows every host.
	Any bool
	// Hosts are host or host:port entries, as CheckSendTo accepts them. A
	// host without a port allows every port on that host.
	Hosts []string
}

// CheckSendTo returns an error if entry is not a host that --send-to accepts.
// A host is a host name or an IP address, with an optional port, and no scheme
// or path.
func CheckSendTo(entry string) error {
	host, port := splitSendTo(entry)
	if host == "" || strings.ContainsAny(host, "/?#@ ") || strings.Contains(entry, "://") {
		return fmt.Errorf("%q is not a host; give a host or host:port such as app:3000, with no scheme or path", entry)
	}
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%q has a port that is not a number from 1 to 65535", entry)
		}
	}
	return nil
}

// splitSendTo splits a --send-to entry into its host and its port. The host is
// in lower case and has no IPv6 brackets. The port is "" if the entry has none.
func splitSendTo(entry string) (host, port string) {
	if h, p, err := net.SplitHostPort(entry); err == nil {
		return strings.ToLower(h), p
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(entry, "["), "]")), ""
}

// names reports whether the policy names addr, a host:port, directly. That is
// the case if the policy allows every host, or has an entry for the host of
// addr with no port or with the port of addr.
func (p SendPolicy) names(addr string) bool {
	if p.Any {
		return true
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	host = strings.ToLower(host)
	for _, entry := range p.Hosts {
		h, pt := splitSendTo(entry)
		if h == host && (pt == "" || pt == port) {
			return true
		}
	}
	return false
}

// allows returns an error if a send may not go to u. A send may go to a host
// that the policy names, a loopback address, or a localhost name (RFC 6761).
// For a localhost name, the dialer of newSendClient then requires that the name
// resolves to loopback.
//
// allows reads the URL before the request goes to the transport. A refused host
// is therefore never dialled, never looked up (not even a DNS resolver hears the
// name) and never handed to a proxy. The rejected alternative is to check in the
// dialer. When the request goes through a proxy, the dialer sees the address of
// the proxy and not the address of the listener. Nothing but u can be reached,
// because a send follows no redirect.
func (p SendPolicy) allows(u *url.URL) error {
	addr := net.JoinHostPort(u.Hostname(), originPort(u))
	if p.names(addr) {
		return nil
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		if ip.IsLoopback() {
			return nil
		}
		return &sendRefused{addr: addr}
	}
	if isLocalhostName(u.Hostname()) {
		return nil
	}
	return &sendRefused{addr: addr}
}

// sendRefused is the error for a delivery that the policy does not allow. It is
// found before liar makes any connection or name lookup.
type sendRefused struct{ addr string }

func (e *sendRefused) Error() string {
	return fmt.Sprintf("%s is not loopback, and only loopback is allowed; name it with --send-to %s, or allow every host with --send-to-any", e.addr, e.addr)
}

// dialSend connects to addr. addr is a listener that allows has passed, or the
// proxy that a send goes through. For a localhost name, dialSend connects only
// to a loopback address that the name resolves to. A resolver that answers
// with another address then cannot take a send, which liar allowed as
// loopback, off the machine.
func dialSend(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{}
	if host, _, err := net.SplitHostPort(addr); err == nil && isLocalhostName(host) {
		d.Control = loopbackOnly(addr)
	}
	return d.DialContext(ctx, network, addr)
}

// loopbackOnly returns the net.Dialer Control check for a send to addr, a
// localhost name: it refuses any resolved address that is not loopback. It is
// a function of its own so a test can run it on an address that no resolver on
// a test machine returns for localhost.
func loopbackOnly(addr string) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		if h, _, err := net.SplitHostPort(address); err == nil {
			if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
				return nil
			}
		}
		return fmt.Errorf("%s resolved to %s, which is not loopback", addr, address)
	}
}

// newSendClient returns the client that every request a route sends goes out
// on, after SendPolicy.allows has passed its URL.
//
// The client uses the proxy that proxy chooses, as a proxy route does. Behind a
// proxy, that is the only way off the machine. The policy is about where the
// request goes, and allows has already checked that, whatever carries the
// request. The client
// follows no redirect, because a 3xx is the answer of the listener and a webhook
// sender does not follow one. The client does not verify certificates, for the
// reason newUpstreamTransport gives: the server that a mock calls back is one
// that the developer runs.
func newSendClient(proxy func(*http.Request) (*url.URL, error)) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:               proxy,
			DialContext:         dialSend,
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // deliberate, see newUpstreamTransport
			TLSHandshakeTimeout: sendTimeout,
			// Without this, Go adds an Accept-Encoding header that the route
			// did not declare, and -v does not show it.
			DisableCompression:  true,
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     30 * time.Second,
		},
		Timeout:       sendTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// dispatch sends the requests that a route's response asked for. It sends them
// one after another, in order, each after its delay. It runs them on a
// goroutine of its own, because the response they follow is already written
// and nothing waits for them. route is the route whose envelope declared the
// requests, such as "POST /jobs". after is the Seq of the tap entry of the
// request that the route answered, or 0 if there is no tap.
//
// A delivery that fails is reported and not retried, and the next delivery
// still goes. A retry policy is behaviour of the mocked provider, and a route
// can declare one as another entry. dispatch reports what a listener answers
// and does nothing else with it: it is never stored, and no route sees it.
func (s *Server) dispatch(route string, after uint64, sends []outbound) {
	s.sending.Go(func() {
		for _, o := range sends {
			if !s.sendWait(o.Delay) {
				return
			}
			s.deliver(route, after, o)
		}
	})
}

// sendWait waits d before a delivery. It reports whether to go on. It returns
// false after EndWaits was called, because the server is shutting down.
func (s *Server) sendWait(d time.Duration) bool {
	if d <= 0 {
		return s.sendCtx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-s.sendCtx.Done():
		return false
	}
}

// deliver sends o and reports the result.
func (s *Server) deliver(route string, after uint64, o outbound) {
	d := delivery{route: route, after: after, method: o.Method, target: o.URL.String(), start: time.Now()}
	req, err := http.NewRequestWithContext(s.sendCtx, o.Method, o.URL.String(), bytes.NewReader(o.Body))
	if err != nil {
		// decodeOutbound checked the method and the URL, so this cannot happen.
		// The error is still reported and not dropped.
		d.err = err
		s.reportDelivery(d)
		return
	}
	req.Header = o.Header.Clone()
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", sendUserAgent)
	}
	if h := req.Header.Get("Host"); h != "" {
		req.Host = h
		req.Header.Del("Host")
	}
	if o.rawBody == nil {
		req.Body, req.ContentLength = http.NoBody, 0
	}
	d.proto = req.Proto
	d.requestHeaders = req.Header.Clone()
	d.requestHeaders.Set("Host", req.Host)
	if req.ContentLength > 0 {
		d.requestHeaders.Set("Content-Length", strconv.FormatInt(req.ContentLength, 10))
	}
	d.requestBody = o.Body

	if err := s.opts.Send.allows(o.URL); err != nil {
		d.err = err
		s.reportDelivery(d)
		return
	}
	d.via = s.via(o.URL)
	resp, err := s.sendClient.Do(req)
	d.elapsed = time.Since(d.start).Round(time.Microsecond)
	if err != nil {
		d.err = err
		s.reportDelivery(d)
		return
	}
	defer resp.Body.Close()
	d.status, d.proto, d.responseHeaders = resp.StatusCode, resp.Proto, resp.Header
	head, _ := io.ReadAll(io.LimitReader(resp.Body, bodyLimit))
	rest, _ := io.Copy(io.Discard, resp.Body)
	d.responseBody, d.responseDropped = head, int(rest)
	d.elapsed = time.Since(d.start).Round(time.Microsecond)
	s.reportDelivery(d)
}

// delivery is one request that liar sent and the answer that came back. It
// holds the facts that the log line, the -v block and the tap entry share.
type delivery struct {
	// route is the route whose envelope declared the request, such as
	// "POST /jobs". after is the Seq of the tap entry of the request that
	// the route answered, or 0 if there is no tap.
	route string
	after uint64

	method, target, proto string
	start                 time.Time
	elapsed               time.Duration
	// via is the proxy that the request went through. It is "" if the
	// request went direct.
	via string

	requestHeaders http.Header
	requestBody    []byte

	// status is 0 if no answer came. err then says why.
	status          int
	err             error
	responseHeaders http.Header
	responseBody    []byte
	responseDropped int
}

// refused reports whether the policy refused the delivery before liar made it.
func (d delivery) refused() bool {
	_, ok := errors.AsType[*sendRefused](d.err)
	return ok
}

// reason returns why no answer came. It leaves out the method and URL that
// url.Error repeats, because every view of the delivery already shows them.
func (d delivery) reason() string {
	if r, ok := errors.AsType[*sendRefused](d.err); ok {
		return r.Error()
	}
	if ue, ok := errors.AsType[*url.Error](d.err); ok {
		return ue.Err.Error()
	}
	return d.err.Error()
}

// summary returns the line that logs a delivery. It is "sent" followed by what
// the line of a request says. If the delivery failed, the reason replaces the
// status.
func (d delivery) summary() string {
	if d.err != nil {
		return fmt.Sprintf("sent %s %s - (failed: %s) %s", d.method, d.target, d.reason(), d.elapsed)
	}
	return fmt.Sprintf("sent %s %s %d %s", d.method, d.target, d.status, d.elapsed)
}

// verbose returns the -v block for a delivery. liar is the client here, so the
// arrows are those of curl: '>' marks what liar sent and '<' marks what it
// received.
func (d delivery) verbose() string {
	var b strings.Builder
	fmt.Fprintf(&b, "* %s, after %s\n", d.summary(), d.route)
	if d.via != "" {
		fmt.Fprintf(&b, "* via proxy %s\n", d.via)
	}
	path := d.target
	if u, err := url.Parse(d.target); err == nil {
		path = u.RequestURI()
	}
	fmt.Fprintf(&b, "> %s %s %s\n", d.method, path, d.proto)
	writeHeaderLines(&b, ">", d.requestHeaders)
	b.WriteString(">\n")
	writeBodyLines(&b, "request body", d.requestBody, 0, false)
	if d.err != nil {
		fmt.Fprintf(&b, "* no answer: %s\n", d.reason())
		return b.String()
	}
	fmt.Fprintf(&b, "< %s %d %s\n", d.proto, d.status, http.StatusText(d.status))
	writeHeaderLines(&b, "<", d.responseHeaders)
	b.WriteString("<\n")
	writeBodyLines(&b, "response body", d.responseBody, d.responseDropped, false)
	return b.String()
}

// tapEntry returns the delivery as the tap keeps it. It is an entry of its own,
// in the order that it happened. It is marked as sent, so a reader can tell it
// from a request that the mock received.
func (d delivery) tapEntry() TapEntry {
	e := TapEntry{
		Time:       d.start,
		Method:     d.method,
		Path:       d.target,
		Proto:      d.proto,
		DurationMs: float64(d.elapsed.Microseconds()) / 1000,
		Request: TapRequest{
			Headers:   d.requestHeaders,
			Body:      string(d.requestBody),
			BodyRead:  true,
			BodyBytes: len(d.requestBody),
		},
		Status:    d.status,
		Headers:   d.responseHeaders,
		Body:      string(d.responseBody),
		BodyBytes: len(d.responseBody) + d.responseDropped,
		Sent:      &TapSent{Route: d.route, After: d.after, Via: d.via},
	}
	if d.err != nil {
		e.Sent.Error = d.reason()
	}
	if e.Headers == nil {
		e.Headers = http.Header{}
	}
	if e.Request.Headers == nil {
		e.Request.Headers = http.Header{}
	}
	return e.cut()
}

// reportDelivery writes the views of a delivery that are on, as report does
// for a request. A refused delivery is also a warning, and -q keeps warnings.
// The route asks for something that the flags do not allow, which is closer to
// a configuration error than to traffic.
func (s *Server) reportDelivery(d delivery) {
	if s.tap != nil {
		s.tap.record(d.tapEntry(), 0)
	}
	if d.refused() {
		s.logWarn(fmt.Sprintf("%s did not send %s %s: %s", d.route, d.method, d.target, d.reason()))
	}
	switch s.opts.Log {
	case LogVerbose:
		s.writeLog(d.verbose())
	case LogSummary:
		if !d.refused() {
			s.writeLog(d.summary() + "\n")
		}
	}
}
