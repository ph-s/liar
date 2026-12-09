// Package eval builds Jsonnet VMs and evaluates routes against a request.
//
// It owns the VM lifecycle and the wiring of the library path and ExtVars. It
// also passes Jsonnet errors through verbatim.
package eval
