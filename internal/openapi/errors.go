package openapi

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode"
)

// messageNames are the property names that can hold liar's own error message in a spec's
// shared error schema. Liar compares them without case. They are the names that APIs commonly
// give to the human-readable text of an error, and they include title and detail from RFC 9457.
var messageNames = []string{"message", "error", "detail", "title", "description"}

// errorField returns the property of m that holds liar's own error message when the router's
// onError:: answers in the shape of m. It returns the first required string property that has
// one of messageNames. If there is none, it returns the first required string property. If
// there is none, it returns "", and liar drops the message and answers the drawn body as it
// is. errorField skips a property whose schema constrains a string by more than its length,
// because liar's text would break the constraint.
func (a *analyzer) errorField(m *model) string {
	if !m.objectish || m.mapOnly {
		return ""
	}
	var first string
	for _, name := range a.requiredOf(m.schema) {
		p := obj(a.resolved(m.props[name]))
		if p == nil || schemaType(p) != "string" || constrainsText(p) {
			continue
		}
		if slices.ContainsFunc(messageNames, func(n string) bool { return strings.EqualFold(n, name) }) {
			return name
		}
		if first == "" {
			first = name
		}
	}
	return first
}

// constrainsText reports whether a string schema limits its value by more than a minimum
// length. If it does, the text that liar writes would not satisfy it.
func constrainsText(s map[string]any) bool {
	for _, k := range []string{"enum", "const", "pattern", "format", "maxLength"} {
		if _, ok := s[k]; ok {
			return true
		}
	}
	return false
}

// errorFill names the properties of the shared error shape that at() sets. A field is ""
// if at() sets no property for it. code is the name of the status as an identifier
// (not_found). message is the spec's own description of the response. status is the status
// itself. A property that the spec gives a value, by an example, a default or a const, keeps
// that value. at() draws the other properties, and a drawn value reads as a placeholder
// (code-738) in every error that the mock answers.
type errorFill struct{ code, message, status string }

// errorFillOf returns the errorFill that at() applies to m, the shared error shape. The
// message argument is the name of the property that holds the error message, or "".
func (a *analyzer) errorFillOf(m *model, message string) errorFill {
	var f errorFill
	if !m.objectish || m.mapOnly {
		return f
	}
	if message != "" && !givenField(m, message) {
		f.message = message
	}
	for _, name := range slices.Sorted(maps.Keys(m.props)) {
		if givenField(m, name) {
			continue
		}
		p := obj(a.resolved(m.props[name]))
		switch n := normName(name); {
		case f.code == "" && (n == "code" || n == "errorcode") && schemaType(p) == "string" && !constrainsText(p):
			f.code = name
		case f.status == "" && n == "status" && schemaType(p) == "integer" && p["enum"] == nil && p["const"] == nil:
			f.status = name
		}
	}
	return f
}

// givenField reports whether new() of m answers the spec's own value for the field name,
// and not a drawn one.
func givenField(m *model, name string) bool {
	for m.alias != nil {
		m = m.alias
	}
	_, lit := givenIn(m.value, name)
	return lit
}

// givenIn reports whether v sets the field name (found), and whether the value it sets is the
// spec's own and not a drawn one (lit). In a sum, the last part that sets the field wins.
func givenIn(v value, name string) (found, lit bool) {
	switch v := v.(type) {
	case litValue:
		rec, ok := v.v.(map[string]any)
		_, has := rec[name]
		return ok && has, ok && has
	case objectValue:
		for _, f := range v.fields {
			if f.name == name {
				_, isLit := f.v.(litValue)
				_, isList := f.v.(listValue)
				return true, isLit || isList
			}
		}
	case sumValue:
		for _, v0 := range slices.Backward(v.parts) {
			if found, lit := givenIn(v0, name); found {
				return true, lit
			}
		}
	}
	return false, false
}

// reasonPhrase returns the name of a status as RFC 9110 gives it. If the status has no name,
// it returns "Status <n>".
func reasonPhrase(status int) string {
	// net/http still names these as RFC 7231 did.
	switch status {
	case 413:
		return "Content Too Large"
	case 414:
		return "URI Too Long"
	case 416:
		return "Range Not Satisfiable"
	case 422:
		return "Unprocessable Content"
	}
	if s := http.StatusText(status); s != "" {
		return s
	}
	return fmt.Sprintf("Status %d", status)
}

// errorCode returns the name of a status as an identifier, such as not_found or im_a_teapot.
func errorCode(status int) string {
	words := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(reasonPhrase(status), "'", "")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return strings.Join(words, "_")
}

// errorMessage returns the message that an error response answers. That is the first sentence
// of the spec's description of the response. If the spec gives no description, or one too long
// for a message, it is the name of the status.
func errorMessage(status int, description string) string {
	s := oneLine(description)
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	if s = strings.TrimSpace(s); s == "" || len(s) > 120 {
		return reasonPhrase(status)
	}
	return s
}
