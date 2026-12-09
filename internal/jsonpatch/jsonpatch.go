// Package jsonpatch applies a JSON Patch (RFC 6902) to a JSON document. The
// document has the types that encoding/json decodes to: map[string]any, []any,
// string, float64, bool and nil. The package is what
// std.native('jsonpatch.attempt') runs. So a mock can answer a PATCH sent as
// application/json-patch+json by changing the record the way the RFC says.
//
// internal/jsonpointer reads every pointer. `liar import` uses the same reading
// to follow the `$ref` of a spec. Apply never changes the document it is given.
// It works on a copy, so a patch that fails halfway leaves nothing applied, as
// §5 requires.
package jsonpatch

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ph-s/liar/internal/jsonkind"
	"github.com/ph-s/liar/internal/jsonpointer"
)

// Apply returns doc with every operation of patch applied in order. If an
// operation fails, Apply returns the error of the first one that failed,
// numbered from 0, and nothing is applied.
func Apply(doc, patch any) (any, error) {
	ops, ok := patch.([]any)
	if !ok {
		return nil, fmt.Errorf("a JSON Patch is an array of operations, got %s", jsonkind.Of(patch))
	}
	doc = clone(doc)
	for i, raw := range ops {
		op, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("operation %d: an operation is an object, got %s", i, jsonkind.Of(raw))
		}
		next, err := apply(doc, op)
		if err != nil {
			return nil, fmt.Errorf("operation %d: %w", i, err)
		}
		doc = next
	}
	return doc, nil
}

func apply(doc any, op map[string]any) (any, error) {
	name, _ := op["op"].(string)
	path, err := member(op, "path")
	if err != nil {
		return nil, err
	}
	switch name {
	case "add", "replace", "test":
		v, ok := op["value"]
		if !ok {
			return nil, fmt.Errorf("%s has no value", name)
		}
		if name == "add" {
			return add(doc, path, clone(v))
		}
		if name == "replace" {
			return replace(doc, path, v)
		}
		return test(doc, path, v)
	case "remove":
		doc, _, err = remove(doc, path)
		return doc, err
	case "move", "copy":
		from, err := member(op, "from")
		if err != nil {
			return nil, err
		}
		if name == "copy" {
			return copyTo(doc, from, path)
		}
		return move(doc, from, path)
	case "":
		return nil, fmt.Errorf("it has no op")
	}
	return nil, fmt.Errorf("op %q is not one of add, remove, replace, move, copy or test", name)
}

// replace implements §4.3. It is a remove and an add at path, which must
// already hold a value.
func replace(doc any, path string, v any) (any, error) {
	if _, err := get(doc, path); err != nil {
		return nil, err
	}
	doc, _, err := remove(doc, path)
	if err != nil {
		return nil, err
	}
	return add(doc, path, clone(v))
}

// test implements §4.6. It returns doc unchanged if path holds a value equal to
// v, and an error otherwise.
func test(doc any, path string, v any) (any, error) {
	got, err := get(doc, path)
	if err != nil {
		return nil, err
	}
	if !equal(got, v) {
		return nil, fmt.Errorf("test failed: %s is not the value given", quote(path))
	}
	return doc, nil
}

// move implements §4.4. It removes the value at from, then adds it at path.
func move(doc any, from, path string) (any, error) {
	if path == from {
		return doc, nil
	}
	// A value cannot be moved into one of its own children.
	if strings.HasPrefix(path, from+"/") {
		return nil, fmt.Errorf("move cannot put %s inside itself, at %s", quote(from), quote(path))
	}
	doc, v, err := remove(doc, from)
	if err != nil {
		return nil, err
	}
	return add(doc, path, v)
}

// copyTo implements §4.5. It adds a copy of the value at from at path.
func copyTo(doc any, from, path string) (any, error) {
	v, err := get(doc, from)
	if err != nil {
		return nil, err
	}
	return add(doc, path, clone(v))
}

// member returns one of the pointers of an operation. The pointer must be a
// string.
func member(op map[string]any, name string) (string, error) {
	v, ok := op[name]
	if !ok {
		return "", fmt.Errorf("it has no %s", name)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("its %s is %s, not a JSON pointer string", name, jsonkind.Of(v))
	}
	if _, err := jsonpointer.Parse(s); err != nil {
		return "", err
	}
	return s, nil
}

func quote(pointer string) string {
	if pointer == "" {
		return "the whole document"
	}
	return fmt.Sprintf("%q", pointer)
}

// get returns the value that path names in doc.
func get(doc any, path string) (any, error) {
	tokens, _ := jsonpointer.Parse(path)
	cur := doc
	for i, tok := range tokens {
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[tok]
			if !ok {
				return nil, fmt.Errorf("nothing at %s", quote(prefix(tokens[:i+1])))
			}
			cur = v
		case []any:
			idx, ok := jsonpointer.Index(tok)
			if !ok || idx >= len(c) {
				return nil, fmt.Errorf("nothing at %s", quote(prefix(tokens[:i+1])))
			}
			cur = c[idx]
		default:
			return nil, fmt.Errorf("nothing at %s: %s is %s", quote(prefix(tokens[:i+1])), quote(prefix(tokens[:i])), jsonkind.Of(cur))
		}
	}
	return cur, nil
}

func prefix(tokens []string) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteString("/" + jsonpointer.Escape(t))
	}
	return b.String()
}

// add puts v at path, as §4.1 says. A member of an object is set. An element of
// an array is inserted before the one at that index. "-" appends. "" replaces
// the whole document.
func add(doc any, path string, v any) (any, error) {
	tokens, _ := jsonpointer.Parse(path)
	if len(tokens) == 0 {
		return v, nil
	}
	parent, err := get(doc, prefix(tokens[:len(tokens)-1]))
	if err != nil {
		return nil, err
	}
	last := tokens[len(tokens)-1]
	switch p := parent.(type) {
	case map[string]any:
		p[last] = v
		return doc, nil
	case []any:
		idx := len(p)
		if last != "-" {
			i, ok := jsonpointer.Index(last)
			if !ok || i > len(p) {
				return nil, fmt.Errorf("%s is past the end of an array of %d", quote(path), len(p))
			}
			idx = i
		}
		grown := make([]any, 0, len(p)+1)
		grown = append(grown, p[:idx]...)
		grown = append(grown, v)
		grown = append(grown, p[idx:]...)
		return replaceAt(doc, tokens[:len(tokens)-1], grown), nil
	}
	return nil, fmt.Errorf("cannot add %s: its parent is %s", quote(path), jsonkind.Of(parent))
}

// remove implements §4.2. It takes the value at path out of doc and returns it.
func remove(doc any, path string) (any, any, error) {
	tokens, _ := jsonpointer.Parse(path)
	v, err := get(doc, path)
	if err != nil {
		return nil, nil, err
	}
	if len(tokens) == 0 {
		return nil, v, nil
	}
	parent, _ := get(doc, prefix(tokens[:len(tokens)-1]))
	last := tokens[len(tokens)-1]
	switch p := parent.(type) {
	case map[string]any:
		delete(p, last)
		return doc, v, nil
	case []any:
		idx, _ := jsonpointer.Index(last)
		shrunk := make([]any, 0, len(p)-1)
		shrunk = append(shrunk, p[:idx]...)
		shrunk = append(shrunk, p[idx+1:]...)
		return replaceAt(doc, tokens[:len(tokens)-1], shrunk), v, nil
	}
	return nil, nil, fmt.Errorf("cannot remove %s", quote(path))
}

// replaceAt puts v where tokens name in doc. That place must exist. A Go slice
// that grows or shrinks is a new slice, so its parent must be told.
func replaceAt(doc any, tokens []string, v any) any {
	if len(tokens) == 0 {
		return v
	}
	parent, _ := get(doc, prefix(tokens[:len(tokens)-1]))
	last := tokens[len(tokens)-1]
	switch p := parent.(type) {
	case map[string]any:
		p[last] = v
	case []any:
		idx, _ := jsonpointer.Index(last)
		p[idx] = v
	}
	return doc
}

// equal reports whether a and b are equal, as §4.6 defines it. Numbers compare
// by value. Objects compare by their members, in any order. Arrays compare
// element by element.
func equal(a, b any) bool {
	switch a := a.(type) {
	case map[string]any:
		bm, ok := b.(map[string]any)
		return ok && equalObjects(a, bm)
	case []any:
		bl, ok := b.([]any)
		return ok && equalArrays(a, bl)
	}
	// Scalars compare by what they encode as, so 1 and 1.0 are one number.
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func equalObjects(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		w, ok := b[k]
		if !ok || !equal(v, w) {
			return false
		}
	}
	return true
}

func equalArrays(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

func clone(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = clone(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = clone(e)
		}
		return out
	}
	return v
}
