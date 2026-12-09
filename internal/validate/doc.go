// Package validate checks a JSON instance against a JSON Schema with an
// embedded validator (github.com/google/jsonschema-go).
//
// The package compiles a schema, resolves it offline, and reports every
// violation an instance has, each at its location in the instance. Two
// properties are structural. First, the package resolves a schema's references
// with no Loader, so a remote `$ref` is an error and never a network call.
// Second, the package asserts `format` for date-time, date, uuid and email
// only, because the library records `format` and asserts none (format.go).
//
// The library stops at its first failure. It reports the path of the failing
// keyword but no location in the instance. violations.go recovers both by
// walking the schema and the instance together.
//
// The library also stops at the first failing property of a Go map, and map
// order changes from run to run. A report that is the library's own would
// therefore vary between runs. For that reason the walk takes apart allOf,
// anyOf and oneOf, and what it reports there is the same on every run.
package validate
