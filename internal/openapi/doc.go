// Package openapi turns an OpenAPI 3.0, 3.1 or 3.2 document into the files of a mock. The files
// are a router, one route file per resource, a Jsonnet model and a JSON Schema per component
// schema, fixtures from the examples in the spec, and the small library that the routes answer
// through.
//
// The package reads the spec as JSON or YAML 1.2. It resolves the local `$ref`s of the spec as
// RFC 6901 reads a pointer. It converts the schemas to JSON Schema 2020-12. It writes the
// Jsonnet that liar serves. The package never fetches anything: a `$ref` that leaves the
// document is an error. It never writes to disk either. Generate returns the files, and the
// caller decides whether the files may be written.
//
// Generate runs in stages. analyze makes every decision and records it in a Plan. emit writes
// the Jsonnet of each file from the Plan alone. render formats that Jsonnet and encodes the
// JSON files. A route answers with liar/http.libsonnet and the other built-in libraries, as a
// route written by hand does. lib/check.libsonnet checks what is in data/. It is embedded in
// this package as a template that is valid Jsonnet as it stands.
//
// The package runs once, at import time. Nothing here is on the request path. A served mock
// reads the generated Jsonnet, not the spec.
package openapi
