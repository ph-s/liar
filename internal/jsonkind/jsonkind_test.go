package jsonkind

import "testing"

func TestOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"null", nil, "null"},
		{"true", true, "boolean"},
		{"false", false, "boolean"},
		{"a number", 1.5, "number"},
		{"zero", 0.0, "number"},
		{"a string", "x", "string"},
		{"the empty string", "", "string"},
		{"an array", []any{1.0}, "array"},
		{"the empty array", []any{}, "array"},
		{"an object", map[string]any{"a": 1.0}, "object"},
		{"the empty object", map[string]any{}, "object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Of(tt.v); got != tt.want {
				t.Errorf("Of(%#v) = %q, want %q", tt.v, got, tt.want)
			}
		})
	}
}

func TestOfRaw(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw  string
		want string
	}{
		{`null`, "null"},
		{`true`, "boolean"},
		{`3`, "number"},
		{`-1e3`, "number"},
		{`"s"`, "string"},
		{`[1,2]`, "array"},
		{`{"a":1}`, "object"},
		{` {"a":1} `, "object"},
		{``, "invalid JSON"},
		{`{`, "invalid JSON"},
		{`undefined`, "invalid JSON"},
		{`{"a":1} {"b":2}`, "invalid JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()
			if got := OfRaw([]byte(tt.raw)); got != tt.want {
				t.Errorf("OfRaw(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}
