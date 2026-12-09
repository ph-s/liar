// Package examples embeds examples/ in the binary. So `liar init <name>` copies
// the example that this binary was built and tested with into the folder of a
// user. The user needs no clone of this repository to find one.
//
// The package lives here, beside the directories it embeds, because go:embed
// cannot reach a parent directory. So cmd/liar cannot embed ../../examples
// itself.
package examples

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"
)

// root holds every example directory. The pattern is one level down so that the
// .go files of this package, which sit beside the examples, are not embedded
// with them. Only directories are examples.
//
//go:embed */*
var root embed.FS

// purposes holds the one line that `liar init` prints beside each name. It is a
// Go table, not a line read from the header comment of each router. Those
// headers are written to be read in full, and their first lines are not
// summaries. examples_test.go fails if a directory has no line here, or if a
// line names no directory.
var purposes = map[string]string{
	"auth-apikey":    "a shared-secret header, checked by a guard that wraps the protected body",
	"auth-basic":     "HTTP Basic, and the WWW-Authenticate challenge most mocks skip",
	"auth-bearer":    "bearer tokens and scopes: the 401/403 split",
	"auth-jwt":       "JWTs verified: the HS256 signature, exp and nbf by the mock's clock, then scopes",
	"component-test": "a page and the mock it calls, which asserts every order the page sends",
	"crud":           "a mock that remembers: create, read, update and delete over a stored collection",
	"echo":           "an echo server: every path answers with the request object a route is given",
	"llm-frontend":   "a mock model to test a chat frontend: OpenAI, Anthropic and Ollama APIs, a scenario per model",
	"minimal":        "the whole convention in one file: a static route, and a list and a lookup from liar/api",
	"proxy":          "one origin for a front end and its mock: undeclared paths go to its dev server",
	"static":         "the smallest useful mock: every route serves a JSON file as it is",
	"static-status":  "one static route per HTTP status code, built from a data file",
	"status":         "every HTTP status code as a route, with delays and a route that fails every third call",
	"validate":       "a request body checked against a JSON Schema, then against business rules",
}

// Names returns the name of every example, sorted.
func Names() []string {
	entries, err := root.ReadDir(".")
	if err != nil {
		return nil // embed.FS cannot fail to read its own root
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// Purpose returns the one-line description of the example called name. It
// returns "" if name is not an example.
func Purpose(name string) string { return purposes[name] }

// Files returns every file of one example. The key is the slash-separated path
// inside the example, such as "data/users.json". If the name is unknown, the
// error names the examples that exist.
func Files(name string) (map[string][]byte, error) {
	if !isExample(name) {
		return nil, fmt.Errorf("unknown example %q, want one of: %s", name, strings.Join(Names(), ", "))
	}
	out := map[string][]byte{}
	err := fs.WalkDir(root, name, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := root.ReadFile(path)
		if err != nil {
			return err
		}
		out[strings.TrimPrefix(path, name+"/")] = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func isExample(name string) bool {
	return slices.Contains(Names(), name)
}
