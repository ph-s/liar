package openapi

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"
)

var jsonnetKeywords = map[string]bool{
	"assert": true, "else": true, "error": true, "false": true, "for": true, "function": true,
	"if": true, "import": true, "importstr": true, "importbin": true, "in": true, "local": true,
	"null": true, "self": true, "super": true, "tailstrict": true, "then": true, "true": true,
}

// reservedLocals are the names that a generated file binds in a scope where a model's
// identifier is also used. A model called `data` or `status` then neither shadows them nor is
// shadowed by them. Each emitter declares the names that its files bind there. The top-level
// locals of the check library are read from the library itself. Every file has std.
var reservedLocals = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{"std": true}
	for _, names := range [][]string{modelLocals, routeLocals, errorsLocals, checkTableLocals, webhooksLocals, {"rand"}, topLevelLocals("check.libsonnet", checkSource)} {
		for _, n := range names {
			out[n] = true
		}
	}
	return out
})

// topLevelLocals returns the names that source binds with local before its final expression.
// The library is embedded, so a library that does not parse is a broken build. A test catches
// it before anyone imports a spec.
func topLevelLocals(name, source string) []string {
	node, err := jsonnet.SnippetToAST(name, source)
	if err != nil {
		panic(fmt.Sprintf("the embedded %s does not parse: %v", name, err))
	}
	var out []string
	for l, ok := node.(*ast.Local); ok; l, ok = l.Body.(*ast.Local) {
		for _, b := range l.Binds {
			if !strings.HasPrefix(string(b.Variable), "$") {
				out = append(out, string(b.Variable))
			}
		}
	}
	return out
}

// namer hands out names that are unique within one namespace. If fold is true, it compares
// names without case, for file names on a filesystem that does the same.
type namer struct {
	taken map[string]bool
	fold  bool
}

func newNamer(fold bool) *namer { return &namer{taken: map[string]bool{}, fold: fold} }

func (n *namer) unique(base string) string {
	name := base
	for i := 2; ; i++ {
		key := name
		if n.fold {
			key = strings.ToLower(key)
		}
		if !n.taken[key] {
			n.taken[key] = true
			return name
		}
		name = base + strconv.Itoa(i)
	}
}

// identifier turns any string into a Jsonnet identifier. The result is not a keyword and not a
// name that the generated files use.
func identifier(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '_' || r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	id := b.String()
	if id == "" || unicode.IsDigit(rune(id[0])) {
		id = "_" + id
	}
	if jsonnetKeywords[id] || reservedLocals()[id] {
		id += "Model"
	}
	return id
}

// fileStem turns a name into one that is readable as a file name. It keeps letters, digits,
// '.', '-' and '_'.
func fileStem(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '.' || r == '-' || r == '_' || r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	stem := strings.Trim(b.String(), ".")
	if stem == "" {
		stem = "_"
	}
	return stem
}

// resourceName returns the name of a route file, made from a tag or a path segment. It
// lowercases the text and writes each run of characters that are not a letter or digit as '-'.
func resourceName(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteRune('-')
			dash = true
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		return "root"
	}
	return name
}
