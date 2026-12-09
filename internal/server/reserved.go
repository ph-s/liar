package server

import (
	"net/http"
	"slices"
	"strings"

	"github.com/ph-s/liar/internal/router"
	"github.com/ph-s/liar/internal/store"
)

// StorePath is where a running mock answers with its written data. GET reads
// the data and DELETE puts it back to the router's initial store. It is under
// router.ReservedPrefix, the one prefix a router cannot declare. So no route
// can shadow it, and it cannot break any router written before it existed.
const StorePath = router.ReservedPrefix + "store"

// storeMethods lists the methods that StorePath answers, sorted, for a 405's
// Allow header. No preflight is answered there (see answersCORS).
var storeMethods = []string{http.MethodDelete, http.MethodGet, http.MethodHead}

// reserved reports whether r is under router.ReservedPrefix. liar answers such
// requests itself and never routes them. A router cannot declare a pattern
// there, and no parameter or wildcard pattern is tried against such a path. The
// path is read decoded, so %5Fliar is _liar too.
func reserved(r *http.Request) bool {
	p := r.URL.Path
	return p+"/" == router.ReservedPrefix || strings.HasPrefix(p, router.ReservedPrefix)
}

// serveReserved answers a request under the reserved prefix. It answers at
// StorePath, ignoring one trailing slash as it does for a route, or with
// liar's own 404.
func (s *Server) serveReserved(w http.ResponseWriter, r *http.Request) {
	// Call s.current as a route request does. A read or a reset right after an
	// edit to store:: then sees the edit and not the data it replaced.
	s.current() //nolint:contextcheck // a reload is shared between requests, so no request's context bounds it; see loader.checks
	if strings.TrimSuffix(r.URL.Path, "/") != StorePath {
		s.readUnroutedBody(r)
		s.respondError(w, r, "", &notFoundError{method: r.Method, path: r.URL.Path, nearest: []string{StorePath}})
		return
	}
	if c := captureOf(r.Context()); c != nil {
		c.MatchedPattern = StorePath
	}
	// No route reads a body here. A body that was sent is still read, as for
	// any route that does not read it, so -v and the tap show what came.
	s.readUnroutedBody(r)
	var snap *store.Snapshot
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		snap = s.store.Current()
	case http.MethodDelete:
		// A reload that changes the initial store does the same, for the same
		// reason. A count that a route answers from is part of the data it
		// serves.
		snap = s.store.Reset()
		s.counters.reset()
	default:
		s.respondError(w, r, StorePath, &methodNotAllowedError{method: r.Method, pattern: StorePath, allowed: slices.Clone(storeMethods)})
		return
	}
	if err := snap.Err(); err != nil {
		// The initial store does not evaluate. Every route that reads the data
		// answers with this error, and so does this path. What the store holds
		// is the last data that did evaluate, and no route can see that.
		s.fail(w, r, StorePath, err)
		return
	}
	body, err := snap.MarshalJSON()
	if err != nil {
		s.fail(w, r, StorePath, err)
		return
	}
	tagStore.set(w.Header())
	w.Header().Set("Content-Type", defaultContentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
