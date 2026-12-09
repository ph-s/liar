package validate

import (
	"fmt"
	"maps"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

// formats holds the `format` values this package asserts. Each entry has a
// check and an example of a valid string, which the violation message names.
// The library records `format` and never asserts it, so a `shipDate` of "next
// week" would pass. A mock that accepts what the real API refuses teaches its
// client the wrong thing.
//
// These four formats are here because an API checks them and each has one
// reading: a date or timestamp that a server parses, an id that it looks up, or
// an address that it sends to. `uri` is not here. An API that declares `uri`
// often answers with a relative or templated link in that field. Refusing such
// a link would make the mock stricter than the API.
var formats = map[string]struct {
	valid   func(string) bool
	example string
}{
	"date-time": {validDateTime, "an RFC 3339 date-time such as 2025-01-01T12:00:00Z"},
	"date":      {validDate, "an RFC 3339 full-date such as 2025-01-01"},
	"uuid":      {uuidRe.MatchString, "a UUID such as 123e4567-e89b-12d3-a456-426614174000"},
	"email":     {validEmail, "an email address such as user@example.com"},
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validDateTime reports whether s is an RFC 3339 date-time. The T and the Z may
// be lower case.
func validDateTime(s string) bool {
	_, err := time.Parse(time.RFC3339Nano, strings.ToUpper(s))
	return err == nil
}

func validDate(s string) bool {
	_, err := time.Parse(time.DateOnly, s)
	return err == nil && len(s) == len(time.DateOnly)
}

// validEmail reports whether s is a bare email address, with no display name and
// no angle brackets. That is what a field that holds an email holds.
func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s
}

// formatViolations returns a violation for each string in instance whose schema
// names a format in formats and that is not valid in that format. Each
// violation has the form "<path>: format: ...".
//
// It walks the same places as the structural walk: properties,
// additionalProperties, items, and a $ref to a root $defs entry. It also walks
// allOf, and every branch of an allOf must hold. Under anyOf or oneOf, a value
// is held only to the alternatives its structure fits. It is a violation only
// if every one of those alternatives refuses it. Which alternative was meant is
// the combinator's question.
func (w *walker) formatViolations(sch *jsonschema.Schema, instance any, path string, depth int) []string {
	if sch == nil || depth >= maxDepth {
		return nil
	}
	if target := w.deref(sch); target != nil {
		return w.formatViolations(target, instance, path, depth+1)
	}

	var out []string
	if s, ok := instance.(string); ok {
		if f, known := formats[sch.Format]; known && !f.valid(s) {
			out = append(out, fmt.Sprintf("%s: format: %q is not %s", path, s, f.example))
		}
	}
	for _, sub := range sch.AllOf {
		out = append(out, w.formatViolations(sub, instance, path, depth+1)...)
	}
	for _, alts := range [][]*jsonschema.Schema{sch.AnyOf, sch.OneOf} {
		out = append(out, w.alternativeFormats(alts, instance, path, depth)...)
	}

	switch v := instance.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			child, declared := sch.Properties[k]
			if !declared {
				child = sch.AdditionalProperties
			}
			out = append(out, w.formatViolations(child, v[k], path+"."+k, depth+1)...)
		}
	case []any:
		for i, elem := range v {
			out = append(out, w.formatViolations(sch.Items, elem, fmt.Sprintf("%s[%d]", path, i), depth+1)...)
		}
	}
	return out
}

// alternativeFormats returns the format violations of the first alternative that
// the instance fits structurally, if every alternative it fits has format
// violations. It returns nil if one alternative fits and holds, or if none
// fits. The structural walk reports the case where none fits.
func (w *walker) alternativeFormats(alts []*jsonschema.Schema, instance any, path string, depth int) []string {
	var first []string
	fits := false
	for _, alt := range alts {
		res, err := w.resolve(alt)
		if err != nil || res.Validate(instance) != nil {
			continue
		}
		v := w.formatViolations(alt, instance, path, depth+1)
		if len(v) == 0 {
			return nil
		}
		if !fits {
			first, fits = v, true
		}
	}
	return first
}
