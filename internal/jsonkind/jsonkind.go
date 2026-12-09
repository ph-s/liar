// Package jsonkind names the type of a JSON value in the words that Jsonnet's
// std.type uses. An error about a value that a router produced then says what
// the author would see from inside the router file. It is its own package
// because eval, store and server all report such errors, and none of them may
// import another for it.
package jsonkind

import "encoding/json"

// Of returns the type name of a decoded JSON value.
func Of(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	default:
		return "object"
	}
}

// OfRaw returns the type name of a JSON value that is not yet decoded. If raw is
// not JSON, it returns "invalid JSON".
func OfRaw(raw []byte) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "invalid JSON"
	}
	return Of(v)
}
