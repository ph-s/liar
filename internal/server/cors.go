package server

import (
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// preflightMaxAge is how long a browser may cache a preflight result. Ten
// minutes is the highest value Chrome honours for the header. A mock's route
// table changes often, so a longer window would mostly cache stale answers.
const preflightMaxAge = 10 * time.Minute

// CORS support exists because liar's users include a frontend developer.
// Without it, a browser app on :3000 that calls a
// mock on :8080 fails its preflight, and every request after it fails too.
// That user could not use liar at all.
//
// CORS is a runtime flag, not router-file syntax. The origin a mock allows is
// a property of the run, not of the API being mocked.
//
// By default liar answers CORS only for an origin on this machine: a loopback
// address or a localhost name, on any scheme and port, which is where a dev
// server runs. Every other site the developer happens to open in the browser
// gets no CORS headers, so the browser hides the mock's answers from it.
// Answering every origin, as liar once did, let any such page read every
// route, read and reset the data at StorePath, and read a proxied upstream.
// A list of allowed origins was rejected: the port of a dev server changes
// from run to run, and --cors-any covers a page served from another host.
// The Host header is not checked, because a mock answers for any host name on
// purpose: code that calls a real API by a name it cannot change reaches the
// mock under that name, and a route tells the names apart by req.host. So a
// page that rebinds a
// name of its own to 127.0.0.1 is same-origin and still reaches the mock;
// SECURITY.md says so.

// corsOrigin returns the value for Access-Control-Allow-Origin. It echoes the
// Origin of the request instead of answering "*", because browsers reject "*"
// for credentialed requests, and echoing works for both kinds. A request with
// no Origin (curl, a health check) gets "*", which costs nothing.
func corsOrigin(r *http.Request) string {
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin
	}
	return "*"
}

// allowsOrigin reports whether CORS answers the Origin of r. A request with no
// Origin is allowed: it does not come from a page on another origin, and it
// gets "*".
func allowsOrigin(r *http.Request, anyOrigin bool) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || anyOrigin {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		return ip.IsLoopback()
	}
	return isLocalhostName(u.Hostname())
}

// answersCORS reports whether liar adds the CORS headers to the response to r
// and answers its preflight. Under router.ReservedPrefix it never does,
// whatever the flags: the data there is for the developer's own tools, which
// send no Origin, and a page that could reset it could break a test run.
func (s *Server) answersCORS(r *http.Request) bool {
	return s.opts.CORS && !reserved(r) && allowsOrigin(r, s.opts.CORSAny)
}

// cors wraps next so that every response CORS answers carries the CORS
// headers. They are added before the handler writes anything, so every branch
// (404, 405, the verbatim 500) has them. A browser drops the body of a response
// that lacks them, which hides the error the developer needs to read.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reserved(r) {
			next.ServeHTTP(w, r)
			return
		}
		// The answer depends on the Origin whether or not it is allowed, so a
		// shared cache must not give one origin's response to another.
		w.Header().Add("Vary", "Origin")
		if !s.answersCORS(r) {
			next.ServeHTTP(w, r)
			return
		}
		writeCORSHeaders(w, r)
		next.ServeHTTP(&exposer{ResponseWriter: w}, r)
	})
}

// exposer sets Access-Control-Expose-Headers when the response headers are
// written, because only then are they final. Until that point the headers can
// still change, whether they come from an envelope or from an upstream.
type exposer struct {
	http.ResponseWriter
	done bool
}

func (e *exposer) WriteHeader(status int) {
	// A 1xx status other than 101 is an interim response, not the final one,
	// so its headers are not the final headers.
	if status >= 200 || status == http.StatusSwitchingProtocols {
		e.expose()
	}
	e.ResponseWriter.WriteHeader(status)
}

func (e *exposer) Write(b []byte) (int, error) {
	e.expose()
	return e.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying connection. The
// Unwrap method of recorder does the same.
func (e *exposer) Unwrap() http.ResponseWriter { return e.ResponseWriter }

// recordUpgrade passes a proxied 101 response on to the recorder underneath.
// The proxy reaches that recorder through this writer.
func (e *exposer) recordUpgrade(upstream http.Header) {
	if u, ok := e.ResponseWriter.(upgradeRecorder); ok {
		u.recordUpgrade(upstream)
	}
}

func (e *exposer) expose() {
	if e.done {
		return
	}
	e.done = true
	h := e.Header()
	h.Set("Access-Control-Expose-Headers", strings.Join(exposedHeaders(h), ", "))
}

// exposedHeaders returns the names of the headers in h that a browser would
// otherwise hide from the page's code. The list starts with LiarHeader, and
// the other names follow in sorted order. Examples are a route's X-Total-Count,
// a Link and a cursor.
//
// Without this, the browser client cannot read the liar marker, and it is the
// client that most needs to tell the error of liar from the error of the mock.
// A page also could not read the headers that it paginates by.
//
// The list leaves out the CORS-safelisted names, which a page can read anyway.
// It also leaves out the names that do not belong to the response from the
// point of view of a page. These are the Access-Control-* headers, Vary (liar
// adds it to every CORS response for caches) and Set-Cookie (a browser never
// exposes it).
func exposedHeaders(h http.Header) []string {
	names := []string{LiarHeader}
	for name := range h {
		if name == LiarHeader || notExposed[name] || strings.HasPrefix(name, "Access-Control-") {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names[1:])
	return names
}

// notExposed holds the response header names that exposedHeaders skips. These
// are the CORS-safelisted names from the Fetch standard, which every page can
// read, then Vary and the names that a page can never be given.
var notExposed = map[string]bool{
	"Cache-Control": true, "Content-Language": true, "Content-Length": true, "Content-Type": true,
	"Expires": true, "Last-Modified": true, "Pragma": true,
	"Vary": true, "Set-Cookie": true, "Set-Cookie2": true,
}

// writeCORSHeaders adds the headers that every CORS response needs, whether
// or not it answers a preflight, for an origin that allowsOrigin allowed.
func writeCORSHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	origin := corsOrigin(r)
	h.Set("Access-Control-Allow-Origin", origin)
	// Without this header, the browser refuses a page that sends cookies
	// (fetch's credentials: 'include'). A route cannot add it to a preflight
	// that liar answers itself. It reaches only an origin that CORS already
	// answers, and the only cookies at stake are the ones the mock set. It is
	// never sent with "*", because browsers reject that pair.
	if origin != "*" {
		h.Set("Access-Control-Allow-Credentials", "true")
	}
}

// isPreflight reports whether r is a CORS preflight, as opposed to a real
// OPTIONS request that a route might want to answer itself. The Fetch standard
// requires both an Origin and an Access-Control-Request-Method. So a router
// file that declares its own OPTIONS handler keeps it.
func isPreflight(r *http.Request) bool {
	return r.Method == http.MethodOptions &&
		r.Header.Get("Origin") != "" &&
		r.Header.Get("Access-Control-Request-Method") != ""
}

// writePreflight answers a preflight for a pattern that matched. The allowed
// methods are the methods of the route, the HEAD that servableMethods
// synthesises, and the OPTIONS request being answered now. Advertising any
// other method would invite a request that then gets a 405. OPTIONS is added
// only if the route did not declare it. Otherwise a route that answers OPTIONS
// would list it twice.
func writePreflight(w http.ResponseWriter, r *http.Request, methods []string) {
	allowed := servableMethods(methods)
	if !slices.Contains(allowed, http.MethodOptions) {
		allowed = append(allowed, http.MethodOptions)
	}
	slices.Sort(allowed)

	h := w.Header()
	tagPreflight.set(h)
	h.Set("Access-Control-Allow-Methods", strings.Join(allowed, ", "))
	// The headers are echoed, not listed. A mock cannot know which headers the
	// app under development will send. If the mock refused one, the browser
	// would show an error and the server would keep no trace of what was asked.
	if reqHeaders := r.Header.Get("Access-Control-Request-Headers"); reqHeaders != "" {
		h.Set("Access-Control-Allow-Headers", reqHeaders)
		h.Add("Vary", "Access-Control-Request-Headers")
	}
	h.Set("Access-Control-Max-Age", strconv.Itoa(int(preflightMaxAge.Seconds())))
	w.WriteHeader(http.StatusNoContent)
}
