package server

import (
	"maps"
	"net/http"
)

// problemContentType is the media type of liar's own error bodies, which are
// RFC 9457 Problem Details. It has no charset parameter, because JSON is UTF-8
// by definition.
const problemContentType = "application/problem+json"

// problemTitles holds the phrases that the IANA HTTP Status Code Registry gives
// for the statuses liar answers itself. They are the phrases of RFC 9110.
// http.StatusText is not used, because it still has the older phrases for some
// statuses (413 is "Request Entity Too Large"). liar/errors.libsonnet holds
// the table for every status a helper answers.
// TestProblemTitlesMatchTheHelpers keeps the two in step.
var problemTitles = map[int]string{
	http.StatusBadRequest:            "Bad Request",
	http.StatusNotFound:              "Not Found",
	http.StatusMethodNotAllowed:      "Method Not Allowed",
	http.StatusRequestEntityTooLarge: "Content Too Large",
	http.StatusBadGateway:            "Bad Gateway",
	http.StatusGatewayTimeout:        "Gateway Timeout",
}

// problem returns the body of one of liar's own errors. It has RFC 9457's
// members for status. detail is the text that this answer used to carry as
// `error`. extra holds extension members, such as a 404's nearest. The body is
// a map, so its members come out in the same order as the bodies of the
// Jsonnet helpers.
func problem(status int, detail string, extra map[string]any) map[string]any {
	body := map[string]any{"type": "about:blank", "status": status, "detail": detail}
	if title, ok := problemTitles[status]; ok {
		body["title"] = title
	}
	maps.Copy(body, extra)
	return body
}
