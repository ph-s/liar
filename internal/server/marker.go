package server

import "net/http"

// LiarHeader marks a response as liar's own and not the router file's. It is
// on every response the server generates itself and on none that a route
// produces. So its absence is a rule that a machine can check: a response
// without Liar came from the router file.
const LiarHeader = "Liar"

// marker is a Liar value. It names one kind of response that liar generates
// itself. It is a type of its own so that nobody can hand a response writer an
// arbitrary string where a marker belongs.
type marker string

// The markers are kept here so the wire, the request log, the reserved-header
// list and the CORS exposure all name the same strings.
const (
	tagConfigError      marker = "config-error"
	tagRejected         marker = "rejected"
	tagInternalError    marker = "internal-error"
	tagNotFound         marker = "not-found"
	tagMethodNotAllowed marker = "method-not-allowed"
	tagBadRequest       marker = "bad-request"
	tagTooLarge         marker = "too-large"
	tagTimeout          marker = "timeout"
	tagPreflight        marker = "preflight"
	tagProxied          marker = "proxied"
	tagBadGateway       marker = "bad-gateway"
	tagStore            marker = "store"
)

// set marks h as carrying the response that m names.
func (m marker) set(h http.Header) { h.Set(LiarHeader, string(m)) }
