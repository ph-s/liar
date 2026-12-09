// Package server serves the route table over HTTP.
//
// It builds the request object, turns an envelope into an http.Response, and
// answers 404 and 405. It also renders Jsonnet errors as readable 500s.
//
// It also owns the concurrency policy. go-jsonnet VMs are not safe for
// concurrent use, so requests are served from a pool of VMs (see
// internal/eval/pool.go).
package server
