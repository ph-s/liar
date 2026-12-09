// Package jsonpointer reads JSON Pointers as RFC 6901 writes them. `liar import`
// uses this reading to follow the `$ref` of a spec. std.native('jsonpatch.attempt')
// uses it to address a document. So the two cannot disagree about what
// "/a~1b/0" names.
package jsonpointer

import (
	"fmt"
	"strconv"
	"strings"
)

// Parse splits a pointer into its reference tokens and unescapes each one. The
// pointer "" is the whole document and has no tokens. Any other pointer starts
// with "/".
func Parse(pointer string) ([]string, error) {
	if pointer == "" {
		return nil, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("%q is not a JSON pointer: it does not start with /", pointer)
	}
	tokens := strings.Split(pointer[1:], "/")
	for i, tok := range tokens {
		for j := 0; j < len(tok); j++ {
			if tok[j] != '~' {
				continue
			}
			if j+1 == len(tok) || tok[j+1] != '0' && tok[j+1] != '1' {
				return nil, fmt.Errorf("%q is not a JSON pointer token: a ~ is written ~0, and a / ~1", tok)
			}
			j++
		}
		tokens[i] = Unescape(tok)
	}
	return tokens, nil
}

// Unescape returns the name that one token stands for. It replaces ~1 before ~0,
// as §4 says, so ~01 is "~1" and not "/".
func Unescape(tok string) string {
	return strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
}

var escaper = strings.NewReplacer("~", "~0", "/", "~1")

// Escape returns name written as one token.
func Escape(name string) string {
	return escaper.Replace(name)
}

// Index returns tok as an array index and reports whether it is one. §4 allows
// only decimal digits with no leading zero. "-" means the element after the
// last, which never exists, so it is not an index.
func Index(tok string) (int, bool) {
	if tok == "" || len(tok) > 1 && tok[0] == '0' {
		return 0, false
	}
	for _, r := range tok {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	i, err := strconv.Atoi(tok)
	return i, err == nil
}
