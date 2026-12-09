package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ph-s/liar/internal/jsonpointer"
)

// Spec is a parsed OpenAPI document in which every `$ref` is local.
type Spec struct {
	root map[string]any
	// src is the spec as read. A warning reads it again to find the line it is about.
	src []byte
	// v30 is true for OpenAPI 3.0. Its schema dialect is converted. The schemas of 3.1 and 3.2
	// are already JSON Schema 2020-12.
	v30 bool
}

// Parse reads an OpenAPI 3.0, 3.1 or 3.2 document, in JSON or YAML, and returns it as a Spec.
func Parse(data []byte) (*Spec, error) {
	doc, err := decode(data)
	if err != nil {
		return nil, err
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, errors.New("not an OpenAPI document: the top level is not an object")
	}
	if v, ok := root["swagger"]; ok {
		return nil, fmt.Errorf("swagger %v is Swagger 2, which liar import does not read; convert it to OpenAPI 3 first", v)
	}
	v30, err := readsVersion(root)
	if err != nil {
		return nil, err
	}
	spec := &Spec{root: root, v30: v30, src: data}
	if err := selfRefs(root); err != nil {
		return nil, err
	}
	if err := spec.checkRefs(root, "#"); err != nil {
		return nil, err
	}
	if err := spec.mediaRefs(root, false); err != nil {
		return nil, err
	}
	return spec, nil
}

// readsVersion returns an error if root does not declare an OpenAPI version that liar import
// reads. Otherwise it reports whether that version is 3.0.
func readsVersion(root map[string]any) (v30 bool, err error) {
	version, _ := root["openapi"].(string)
	switch {
	case strings.HasPrefix(version, "3.0."), version == "3.0":
		return true, nil
	// The schemas of 3.2 are JSON Schema 2020-12, as those of 3.1 are, so a 3.2 spec is read
	// as a 3.1 one. What 3.2 adds is read wherever the import meets it, whatever version the
	// spec declares. A 3.1 spec that follows the standard has no such field.
	case strings.HasPrefix(version, "3.1."), version == "3.1",
		strings.HasPrefix(version, "3.2."), version == "3.2":
		return false, nil
	case version == "":
		return false, errors.New("not an OpenAPI document: it has no openapi version")
	default:
		return false, fmt.Errorf("openapi %s is not a version liar import reads (3.0, 3.1 and 3.2 are)", version)
	}
}

// decode reads JSON with encoding/json and anything else as YAML 1.2 (see decodeYAML).
// JSON is also YAML, but encoding/json is faster and names the offset of a syntax error.
func decode(data []byte) (any, error) {
	trimmed := bytes.TrimLeft(data, " \t\r\n\ufeff")
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var doc any
		if err := json.Unmarshal(trimmed, &doc); err != nil {
			return nil, fmt.Errorf("reading JSON: %w", err)
		}
		return doc, nil
	}
	return decodeYAML(data)
}

// dataKeywords are the keywords whose value is data. Liar copies that value as it is and does
// not look in it for references. A `$ref` inside an example is a value an API returns, not a
// pointer.
var dataKeywords = map[string]bool{"example": true, "examples": true, "default": true, "const": true, "enum": true}

// isData reports whether the keyword k holds data. That is true for a member of dataKeywords
// and for an `x-` extension. The spec leaves an extension free-form, so a tool's own `$ref`
// inside one points at nothing here.
func isData(k string) bool { return dataKeywords[k] || strings.HasPrefix(k, "x-") }

// nameMaps are the keywords whose value is an object keyed by names that the spec chooses.
// Each value is a schema, a response or the like. Inside one, a key such as `example` or
// `default` is a name, not a keyword. A property called example is a schema, and
// `responses: { default: ... }` is the response for every other status.
var nameMaps = map[string]bool{
	"properties": true, "patternProperties": true, "$defs": true, "definitions": true,
	"dependentSchemas": true, "schemas": true, "responses": true, "parameters": true,
	"requestBodies": true, "headers": true, "content": true, "paths": true, "callbacks": true,
	"links": true, "securitySchemes": true, "pathItems": true, "encoding": true,
	"variables": true, "webhooks": true, "mediaTypes": true,
}

// refFunc is the function that walkRefs calls for each reference.
type refFunc func(ref, at string, holder map[string]any) error

// walkRefs calls fn for every `$ref` string under v that is a reference and not data. It passes
// fn the JSON pointer of the object that holds the `$ref`, and that object. names is true if
// v's own keys are names (see nameMaps).
//
// In a schema, `examples` is a list of values, which is data. In a media type, it is a map of
// Example Objects. Each of those may itself be a reference, and holds its value as data. The
// walk visits the map form one level deep only.
func walkRefs(v any, at string, names bool, fn refFunc) error {
	switch v := v.(type) {
	case map[string]any:
		return walkObjectRefs(v, at, names, fn)
	case []any:
		for i, e := range v {
			if err := walkRefs(e, at+"/"+strconv.Itoa(i), false, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// walkObjectRefs is walkRefs for an object. It visits the object's own `$ref`, then each
// member's, in key order.
func walkObjectRefs(v map[string]any, at string, names bool, fn refFunc) error {
	if ref, ok := v["$ref"].(string); ok {
		if err := fn(ref, at, v); err != nil {
			return err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(v)) {
		here := at + "/" + jsonpointer.Escape(k)
		if names || !isData(k) {
			if err := walkRefs(v[k], here, !names && nameMaps[k], fn); err != nil {
				return err
			}
			continue
		}
		if k != "examples" {
			continue
		}
		if err := exampleRefs(v[k], here, fn); err != nil {
			return err
		}
	}
	return nil
}

// exampleRefs calls fn for each Example Object in examples that is a reference. Here examples
// is a media type's map of Example Objects. A schema's examples are a list of values and hold
// none.
func exampleRefs(examples any, at string, fn refFunc) error {
	m, ok := examples.(map[string]any)
	if !ok {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(m)) {
		if ref, ok := obj(m[name])["$ref"].(string); ok {
			if err := fn(ref, at+"/"+jsonpointer.Escape(name), obj(m[name])); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkRefs returns an error for the first `$ref` that breaks one of three rules. It refuses
// a `$ref` that is not a JSON pointer into this document, so liar never fetches anything. It
// refuses a `$ref` that points at nothing, so the generated files never replace a missing part
// with a guess. It refuses, once and here, a chain of references that returns to where it
// began, so that following a chain later cannot fail. The error names where it found the
// `$ref`.
func (s *Spec) checkRefs(v any, at string) error {
	return walkRefs(v, at, false, func(ref, at string, _ map[string]any) error {
		if !strings.HasPrefix(ref, "#") {
			return fmt.Errorf("%s: $ref %q points outside this file; liar import resolves only local references (#/...) and fetches nothing", at, ref)
		}
		if _, err := s.lookup(ref); err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
		if err := s.refCycle(ref); err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
		return nil
	})
}

// selfRefs rewrites each `$ref` that names this document by its OpenAPI 3.2 `$self` URI, as a
// local reference. The `$ref` may be absolute or relative to `$self`. For example, it rewrites
// "https://example.com/api.yaml#/components/schemas/Pet" to "#/components/schemas/Pet". Every
// later step then reads one form. A reference to any other document stays as it is, and
// checkRefs refuses it.
//
// selfRefs does not read a schema's own `$id` as a base URI. A spec that names itself through
// one is rare, and resolving the base URIs of JSON Schema is a job of its own.
func selfRefs(root map[string]any) error {
	self, ok := root["$self"].(string)
	if !ok {
		return nil
	}
	base, err := url.Parse(self)
	if err != nil {
		return fmt.Errorf("$self %q is not a URI reference: %w", self, err)
	}
	base.Fragment, base.RawFragment = "", ""
	return walkRefs(root, "#", false, func(ref, _ string, holder map[string]any) error {
		if strings.HasPrefix(ref, "#") {
			return nil
		}
		u, err := url.Parse(ref)
		if err != nil {
			return nil // checkRefs refuses it as outside the file, and names where it is
		}
		target := base.ResolveReference(u)
		frag := target.EscapedFragment()
		target.Fragment, target.RawFragment = "", ""
		if target.String() == base.String() {
			holder["$ref"] = "#" + frag
		}
		return nil
	})
}

// mediaRefs replaces each media type under v that is a `$ref` with the Media Type Object that
// it names. OpenAPI 3.2 allows such a `$ref` to point into components/mediaTypes. mediaRefs
// follows a chain of them. Every step that reads the content of a request body or a response
// then reads one form. checkRefs has already refused a reference that leaves the file or goes
// round in a cycle. names is true if v's own keys are names, as walkRefs reads them.
func (s *Spec) mediaRefs(v any, names bool) error {
	switch v := v.(type) {
	case map[string]any:
		return s.objectMediaRefs(v, names)
	case []any:
		for _, e := range v {
			if err := s.mediaRefs(e, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// objectMediaRefs is mediaRefs for an object. It handles the media types of the object's
// content, then each member.
func (s *Spec) objectMediaRefs(v map[string]any, names bool) error {
	for _, k := range slices.Sorted(maps.Keys(v)) {
		if !names && isData(k) {
			continue
		}
		if !names && k == "content" {
			if err := s.inlineMedia(obj(v[k])); err != nil {
				return err
			}
		}
		if err := s.mediaRefs(v[k], !names && nameMaps[k]); err != nil {
			return err
		}
	}
	return nil
}

// inlineMedia replaces each media type in content that is a reference with the object it names.
func (s *Spec) inlineMedia(content map[string]any) error {
	for _, mt := range slices.Sorted(maps.Keys(content)) {
		if _, ok := obj(content[mt])["$ref"].(string); !ok {
			continue
		}
		target, err := s.deref(content[mt])
		if err != nil {
			return fmt.Errorf("content %s: %w", mt, err)
		}
		if target != nil {
			content[mt] = target
		}
	}
	return nil
}

// refCycle follows ref through objects that are only a reference to another object. It returns
// an error if the chain comes back to a reference it already passed.
func (s *Spec) refCycle(ref string) error {
	var chain []string
	seen := map[string]bool{}
	for {
		chain = append(chain, ref)
		if seen[ref] {
			return fmt.Errorf("$ref cycle: %s", strings.Join(chain, " -> "))
		}
		seen[ref] = true
		target, err := s.lookup(ref)
		if err != nil {
			return nil // checkRefs reports it where it is written
		}
		next, ok := obj(target)["$ref"].(string)
		if !ok || !strings.HasPrefix(next, "#") {
			return nil
		}
		ref = next
	}
}

// lookup returns the value that a local `$ref` such as #/components/schemas/Pet points at.
func (s *Spec) lookup(ref string) (any, error) {
	tokens, err := refTokens(ref)
	if err != nil {
		return nil, err
	}
	var cur any = s.root
	for _, tok := range tokens {
		switch c := cur.(type) {
		case map[string]any:
			next, ok := c[tok]
			if !ok {
				return nil, fmt.Errorf("$ref %q: nothing at %q", ref, tok)
			}
			cur = next
		case []any:
			i, ok := jsonpointer.Index(tok)
			if !ok || i >= len(c) {
				return nil, fmt.Errorf("$ref %q: no element %q", ref, tok)
			}
			cur = c[i]
		default:
			return nil, fmt.Errorf("$ref %q: %q is inside a value that is not an object or array", ref, tok)
		}
	}
	return cur, nil
}

// refTokens splits a local `$ref` into JSON Pointer tokens, as RFC 6901 §6 reads a JSON
// Pointer in a URI fragment. First it percent-decodes the whole fragment, so %2F becomes a "/"
// and separates two tokens. Then it splits the result. It unescapes each token as ~1 first
// and ~0 second (§4), so ~01 becomes "~1". A "/" inside a name is written ~1, and a "~" is
// written ~0. "#" alone is the whole document.
func refTokens(ref string) ([]string, error) {
	frag, err := url.PathUnescape(strings.TrimPrefix(ref, "#"))
	if err != nil || !utf8.ValidString(frag) {
		return nil, fmt.Errorf("$ref %q: the fragment is not percent-encoded UTF-8", ref)
	}
	if frag == "" {
		return nil, nil
	}
	if !strings.HasPrefix(frag, "/") {
		return nil, fmt.Errorf("$ref %q is not a JSON pointer", ref)
	}
	tokens, err := jsonpointer.Parse(frag)
	if err != nil {
		return nil, fmt.Errorf("$ref %q: %w", ref, err)
	}
	return tokens, nil
}

// deref follows `$ref`s until it reaches an object that is not one, and returns that object.
// Use it for the parts of a spec that are not schemas: responses, request bodies, examples
// and parameters. Their references are only ever replaced. A schema's `$ref` to a component
// stays, because that is what becomes a model.
//
// Parse has already refused a cycle and a reference to nothing. An error here means that the
// spec did not come through Parse.
func (s *Spec) deref(v any) (map[string]any, error) {
	seen := map[string]bool{}
	for {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, nil
		}
		ref, ok := m["$ref"].(string)
		if !ok {
			return m, nil
		}
		if seen[ref] {
			return nil, fmt.Errorf("$ref cycle through %s", ref)
		}
		seen[ref] = true
		next, err := s.lookup(ref)
		if err != nil {
			return nil, err
		}
		v = next
	}
}

// fragment returns a JSON pointer written as a URI fragment. As RFC 6901 §6 says, it
// percent-encodes each character that RFC 3986 does not allow in a fragment.
func fragment(pointer string) string {
	return "#" + (&url.URL{Fragment: pointer}).EscapedFragment()
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
