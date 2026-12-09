package openapi

import "testing"

// TestUnreadExpression checks that unreadExpression returns the first runtime expression
// of a callback key that a generated route does not read. The import then skips that
// callback, and does not write a URL that the route would fail on.
func TestUnreadExpression(t *testing.T) {
	t.Parallel()
	tests := []struct {
		key, want string
	}{
		{"{$request.body#/callbackUrl}", ""},
		{"$request.body#/callbackUrl", ""},
		{"{$request.query.to}/jobs/{$request.path.id}?by={$method}&of={$url}", ""},
		{"{$request.header.X-Hook}{$response.header.Location}?id={$response.body#/id}", ""},
		{"http://localhost:3000/hooks", ""},
		{"{$request.body}", "$request.body"},
		{"{$request.body#callbackUrl}", "$request.body#callbackUrl"},
		{"{$request.query.}", "$request.query."},
		{"{$statusCode}/x", "$statusCode"},
		{"$response.body", "$response.body"},
		{"{$request.body#/a}/{$statusCode}", "$statusCode"},
		{"{$request.body#/a", "{$request.body#/a"},
		{"$request.body#/a}/x{", "$request.body#/a}/x{"},
		{"x}/{$url}", "x}/{$url}"},
		{"{$response.body#/links/0}", "$response.body#/links/0"},
		{"{$request.body#/a~1b/~0x}", ""},
	}
	for _, tt := range tests {
		if got := unreadExpression(tt.key); got != tt.want {
			t.Errorf("unreadExpression(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}
