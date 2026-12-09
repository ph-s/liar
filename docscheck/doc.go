// Package docscheck holds the docs' pages in docs/ to what liar's own tests write: the binary's
// surface in cmd/liar/testdata/cli.json, the flag and variable tables in
// cmd/liar/testdata/reference.md, the kinds of file an import writes in
// cmd/liar/testdata/import-layout.txt, the router's JSON Schemas in schema/, and the plugin's
// templates and install skill. It has no code but its tests, and it reads those files instead of
// importing the packages that write them, so a page is held to what a user of the binary sees.
//
//	go test ./docscheck           # hold the pages to the files
//	go test ./docscheck -update   # rewrite the tables the pages generate from them
//
// Run the second after go test ./cmd/liar -update, which rewrites the files it reads.
package docscheck
