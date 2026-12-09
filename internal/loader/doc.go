// Package loader loads a mock. A mock is a router file that is read into a
// route table. A load also reports warnings about the routes and about the
// hidden checks:: field, and lists the files that the router depends on. For
// serving, it also builds a pool of VMs that have read the router, and the
// store that the mock starts with.
//
// The serve command, `liar routes`, the routes tool of `liar mcp` and
// `liar import` all load through this package. So none of them can miss a
// problem that another reports. The package knows nothing of HTTP.
// internal/server serves what a load produces.
package loader
