package eval

import (
	"os"

	"github.com/google/go-jsonnet"
)

// importError opens each warning of ImportErrors. Jsonnet's own error follows it on
// a line of its own, so that it reaches the reader verbatim.
const importError = "a file that the router imports has an error, so each route that reads it answers 500; fix the line that Jsonnet names:"

// ImportErrors returns a load warning for each Jsonnet file that has a static
// error: it does not parse, or it names a variable that nothing defines. It reads
// the router, the ExtFiles files and every Jsonnet file that they import, as
// UnknownNatives does.
//
// Jsonnet reads an imported file when its value is first needed. A file that only
// a route function reads is read when a request reaches that route, which then
// answers 500. So a load that succeeds says nothing about it. Failing the load on
// it was rejected: the routes that do not read the file still serve, as they did,
// and a warning makes `liar check` exit 3. A file that liar finds through a
// library path is not read, as UnknownNatives does not read it.
func (v *VM) ImportErrors() []string {
	var out []string
	for _, file := range jsonnetSources(v.WatchRoots()) {
		src, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if _, err := jsonnet.SnippetToAST(file, string(src)); err != nil {
			out = append(out, importError+"\n"+err.Error())
		}
	}
	return out
}
