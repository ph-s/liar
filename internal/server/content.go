package server

import (
	"mime"
	"strings"
)

// defaultContentType is the Content-Type that liar uses when an envelope
// declares none.
const defaultContentType = "application/json"

// isJSON reports whether contentType carries a JSON body, for both a request
// and a response. JSON types are application/json, text/json and the +json
// structured suffix (application/problem+json, application/vnd.api+json). For
// any other type, the body is opaque text that liar writes through verbatim.
func isJSON(contentType string) bool {
	t := normalizeMediaType(contentType)
	return t == "application/json" || t == "text/json" || strings.HasSuffix(t, "+json")
}

// normalizeMediaType returns contentType in lower case, without its parameters.
// "Application/JSON; charset=utf-8" and "application/json" are then one type.
func normalizeMediaType(contentType string) string {
	if contentType == "" {
		return ""
	}
	if t, _, err := mime.ParseMediaType(contentType); err == nil {
		return t
	}
	// The value does not parse, for example because of a stray parameter. Use
	// the part before the first ";" and do not discard a type that the user
	// clearly meant.
	t, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(t))
}
