package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
)

// nearestLimit is the most patterns that a 404 names. It leaves room for the
// route that was meant and a sibling or two, and it is few enough to read at a
// glance.
const nearestLimit = 3

// respondError answers a request that no router's onError:: shapes. Three kinds
// of request are like this. One is a request under /_liar/, which is the API of
// liar and not the mocked one. One is a proxy request. One is a request that a
// router which did not load answers.
func (s *Server) respondError(w http.ResponseWriter, r *http.Request, pattern string, err error) {
	s.answer(w, r, nil, pattern, err)
}

// answer writes the response for err. It is the one place where an error
// becomes a status, a marker and a body. It returns the marker that it wrote,
// or "" if it wrote nothing. g is the generation that r resolved, or nil if r
// has none. pattern is the route that r matched, or "" if none matched. Only
// the message of a timeout needs pattern.
//
// A client mistake (400, 404, 405, 413), a timeout and a failed upstream get
// a JSON answer from liar. The caller is an API client that will try to parse
// the response. The router's onError:: can reshape the four client mistakes
// (answerClient).
//
// A config error is a broken router or a bad envelope. It is a 500 whose body
// is the error text and nothing else. A rejection (an error that a route
// raised with http.reject) is answered the same way under its own marker. For an *eval.Error, that text is the
// Jsonnet output with file, line and import stack. It is passed through
// verbatim, and is not reformatted, truncated or prefixed. The text/plain type
// makes it readable in a browser as well as a terminal. A failure of liar
// itself (*eval.InternalError) is the one 500 that does not carry its text. It
// says so in a short body and keeps its detail for stderr.
//
// answer only writes. reportConfigError prints a config error and sends the
// --strict signal. A router that failed to load had its trace printed once,
// when it failed. The trace is not printed again for each request that the
// router answers.
func (s *Server) answer(w http.ResponseWriter, r *http.Request, g *generation, pattern string, err error) marker {
	var (
		client   clientError
		proxy    *proxyError
		internal *eval.InternalError
	)
	switch {
	case errors.Is(err, errClientGone):
		// The client left, so there is nothing useful to write.
		return ""
	case errors.As(err, &client):
		return s.answerClient(w, r, g, client)
	case errors.Is(err, errEvaluationTimeout):
		// This never goes through the onError:: of the router, because the
		// router is what did not finish.
		return writeProblem(w, tagTimeout, http.StatusGatewayTimeout, problem(http.StatusGatewayTimeout,
			fmt.Sprintf("route %s %s did not finish within %s and was stopped", r.Method, pattern, s.timeout), nil))
	case errors.As(err, &proxy):
		return writeProblem(w, tagBadGateway, http.StatusBadGateway, problem(http.StatusBadGateway, proxy.Error(), nil))
	case errors.As(err, &internal):
		// This is a failure of liar, not of the router. The client is told so.
		// It does not get a Go stack that it could read as a mistake in its
		// file.
		return writeText(w, tagInternalError, http.StatusInternalServerError,
			"liar hit an internal error while serving this request. That is a bug in liar, not in the liar file; the detail is on liar's stderr.")
	case eval.Rejected(err):
		// The route said the request is wrong, on purpose. It keeps the 500 and
		// the verbatim text of config-error, so only the marker tells the two
		// apart. A 4xx was rejected: the client is the component under test,
		// and its code handles a 4xx as an ordinary answer, where a test that
		// does not read the marker would pass. It never goes through
		// onError::, which would dress it as the mocked API's own error.
		return writeText(w, tagRejected, http.StatusInternalServerError, err.Error())
	default:
		if c := captureOf(r.Context()); c != nil {
			c.Hint = eval.HintOf(err)
		}
		return writeText(w, tagConfigError, http.StatusInternalServerError, err.Error())
	}
}

// answerClient writes the answer of liar to a client mistake. The body is the
// body of liar, or the body that the onError:: of the router makes of it if
// the router of g declares one. The status, the marker and the headers of liar
// are the same in both cases. A marked response is therefore still a response
// of liar, whatever its body says. If the onError:: function fails, that is
// not a second failure. liar serves its own body, and -v and the tap say why.
func (s *Server) answerClient(w http.ResponseWriter, r *http.Request, g *generation, e clientError) marker {
	a := e.answer()
	if g != nil && g.onError {
		input := map[string]any{"marker": string(a.tag), "status": a.status, "message": e.Error(), "method": r.Method, "path": r.URL.Path}
		maps.Copy(input, a.input)
		header, body, err := s.shape(r.Context(), g, a.status, input)
		if err == nil {
			h := w.Header()
			maps.Copy(h, header)
			maps.Copy(h, a.header)
			a.tag.set(h)
			w.WriteHeader(a.status)
			_, _ = w.Write(body)
			return a.tag
		}
		if c := captureOf(r.Context()); c != nil {
			c.OnError = err.Error()
		}
	}
	maps.Copy(w.Header(), a.header)
	return writeProblem(w, a.tag, a.status, a.body)
}

// shape calls the onError:: of g with input on one of the VMs of g, as a route
// is called. It returns the headers and the rendered body of the answer for
// status.
func (s *Server) shape(ctx context.Context, g *generation, status int, input map[string]any) (http.Header, []byte, error) {
	vm, err := g.pool.Get(ctx)
	if err != nil {
		return nil, nil, errClientGone
	}
	var trace *bytes.Buffer
	capture := captureOf(ctx)
	if capture != nil {
		trace = &bytes.Buffer{}
	}
	evalCtx, cancel := eval.WithTimeout(ctx, s.timeout)
	raw, _, err := vm.OnError(evalCtx, input, traceWriter(trace))
	cancel()
	g.pool.Put(vm)
	if capture != nil && trace.Len() > 0 {
		capture.Trace = trace.Bytes()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, nil, fmt.Errorf("the router's onError:: did not finish within %s and was stopped", s.timeout)
	}
	if err != nil {
		return nil, nil, err
	}
	rawBody, rawHeaders, err := loader.OnErrorAnswer(raw)
	if err != nil {
		return nil, nil, err
	}
	env := &envelope{Status: status, Body: rawBody, Headers: http.Header{}}
	if rawHeaders != nil {
		if env.Headers, err = decodeHeaders(onErrorWho, rawHeaders); err != nil {
			return nil, nil, err
		}
	}
	if env.Headers.Get("Content-Type") == "" {
		env.Headers.Set("Content-Type", defaultContentType)
	}
	body, err := s.render(onErrorWho, env)
	if err != nil {
		return nil, nil, err
	}
	return env.Headers, body, nil
}

// onErrorWho is how a message names the result of onError::. A message about
// the envelope of a route names the route instead.
const onErrorWho = "the router's onError:: result"

// traceWriter returns b as an io.Writer, or nil if b is nil. A nil
// *bytes.Buffer in an interface is not a nil interface.
func traceWriter(b *bytes.Buffer) io.Writer {
	if b == nil {
		return nil
	}
	return b
}

// fail is failIn for a request with no generation, as respondError is for
// answer.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, pattern string, err error) {
	s.failIn(w, r, nil, pattern, err)
}

// failIn answers r, which resolved g, with the response for err. If err is a
// config error or a rejection, failIn also reports it.
func (s *Server) failIn(w http.ResponseWriter, r *http.Request, g *generation, pattern string, err error) {
	switch s.answer(w, r, g, pattern, err) {
	case tagConfigError, tagInternalError:
		s.reportConfigError(err)
	case tagRejected:
		// Printed as a config error is, so a CI job that shut down under
		// --strict shows why on stderr. A rejection has no hint.
		s.logError(err.Error())
		s.signalStrict(err)
	}
}

// reportConfigError prints a config error that was just served. Under --strict
// it also signals the error. For an *eval.InternalError, it prints the detail
// that the response left out.
func (s *Server) reportConfigError(err error) {
	s.logError(eval.WithHint(err))
	s.signalStrict(err)
}

// signalStrict ends the process under --strict after a config error or a
// rejection has been served. The send is non-blocking. The buffer holds the first error. After a
// shutdown starts, a later concurrent failure has nothing to add. The caller
// sends the signal after the body is on the wire, so the client always gets the
// full verbatim text.
func (s *Server) signalStrict(err error) {
	if !s.opts.Strict {
		return
	}
	select {
	case s.configErrors <- err:
	default:
	}
}

// writeProblem writes one of the errors of liar as Problem Details. Every body
// that it receives is made of strings, numbers and lists of strings, which
// always marshal.
func writeProblem(w http.ResponseWriter, m marker, status int, body map[string]any) marker {
	b, _ := json.Marshal(body)
	m.set(w.Header())
	w.Header().Set("Content-Type", problemContentType)
	w.WriteHeader(status)
	_, _ = w.Write(b)
	return m
}

// writeText writes one of the plain-text bodies of liar.
func writeText(w http.ResponseWriter, m marker, status int, body string) marker {
	m.set(w.Header())
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body)) //nolint:gosec // text/plain is not run as markup by a browser
	return m
}

// handlerMethod returns the declared method whose handler answers a request
// made with method. The second result is false if no declared method does. The
// answer is method itself, or GET for a HEAD request when the route does not
// declare HEAD.
//
// liar synthesises HEAD because a route that answers GET can always answer HEAD
// (net/http discards the body itself), and every probe, health check and
// `curl -I` sends one. It does not synthesise methods in general. HEAD is the
// one exception, because the alternative is a 405 for a request that the route
// can demonstrably serve.
func handlerMethod(method string, declared []string) (string, bool) {
	if slices.Contains(declared, method) {
		return method, true
	}
	if method == http.MethodHead && slices.Contains(declared, http.MethodGet) {
		return http.MethodGet, true
	}
	return "", false
}

// servableMethods returns the methods that a route answers. These are the
// methods that it declares, and each method that handlerMethod synthesises.
func servableMethods(declared []string) []string {
	methods := slices.Clone(declared)
	if _, ok := handlerMethod(http.MethodHead, declared); ok && !slices.Contains(methods, http.MethodHead) {
		methods = append(methods, http.MethodHead)
	}
	return methods
}
