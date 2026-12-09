// Package router parses route patterns and matches request paths against the
// route table.
//
// It owns pattern parsing, specificity ranking, load-time validation and path
// matching. Extracting the route table from a router file (walking
// std.objectFields without forcing values) happens in internal/eval. This
// package consumes the result.
package router
