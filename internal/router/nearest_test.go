package router

import (
	"slices"
	"testing"
)

// TestNearest tests the patterns that Nearest suggests. The table in the
// fixture, in the order that Lookup tries it, is /users/me,
// /users/{id}/posts, /users/{id}, /files/{path...}, /health, /orders and
// /users. Two patterns at equal distance keep this order.
func TestNearest(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "nearest.jsonnet")
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	tests := []struct {
		name string
		path string
		want []string
	}{
		{
			// /users is one gap away. /users/me and /users/{id} are two gaps
			// away and tie, so the order of the table decides. /users/{id}/posts
			// is three gaps away, which is past the cap.
			name: "a prefix the table does not have",
			path: "/api/users",
			want: []string{"/users", "/users/me", "/users/{id}"},
		},
		{
			// /users is one typo away. /users/{id} is one gap, {id} taking "usres"
			// itself, which beats /users/me's typo plus a gap.
			name: "two letters swapped",
			path: "/usres",
			want: []string{"/users", "/users/{id}", "/users/me"},
		},
		{name: "a singular for a plural, a parameter taking the id", path: "/user/7", want: []string{"/users/{id}", "/users/{id}/posts", "/users"}},
		{name: "one segment too many", path: "/users/7/comments", want: []string{"/users/{id}", "/users/{id}/posts", "/users"}},
		{name: "only one pattern is near", path: "/orders/5", want: []string{"/orders"}},
		{name: "a case-only difference", path: "/HEALTH", want: []string{"/health"}},
		{name: "a wildcard needs a segment the path lacks", path: "/files", want: []string{"/files/{path...}"}},
		{name: "a typo before a wildcard", path: "/file/a/b", want: []string{"/files/{path...}"}},
		{name: "a decoded segment is what is compared", path: "/heal%74h/x", want: []string{"/health"}},
		{name: "nothing shares a literal with the path", path: "/nope", want: []string{}},
		{
			// {id} would take "7", but a parameter alone is no evidence of what
			// the caller meant. Every pattern with a parameter would be near
			// every path of its length.
			name: "a parameter alone makes nothing near",
			path: "/nope/7",
			want: []string{},
		},
		{name: "the root shares nothing", path: "/", want: []string{}},
		{name: "a path Lookup cannot split", path: "/users/%zz", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, ok := table.Lookup(tt.path); ok {
				t.Fatalf("Lookup(%q) matched; a nearest-pattern case must be a 404", tt.path)
			}
			got := table.Nearest(tt.path, 3)
			if !slices.Equal(got, tt.want) || (got == nil) != (tt.want == nil) {
				t.Errorf("Nearest(%q) = %#v, want %#v", tt.path, got, tt.want)
			}
		})
	}
}

func TestNearestLimit(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "nearest.jsonnet")
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	tests := []struct {
		limit int
		want  []string
	}{
		{1, []string{"/users"}},
		{2, []string{"/users", "/users/me"}},
		{10, []string{"/users", "/users/me", "/users/{id}", "/users/{id}/posts"}},
		{0, nil},
	}
	for _, tt := range tests {
		if got := table.Nearest("/api/users", tt.limit); !slices.Equal(got, tt.want) {
			t.Errorf("Nearest(/api/users, %d) = %v, want %v", tt.limit, got, tt.want)
		}
	}
}

func TestIsTypo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string // Lowercase, as Nearest passes them.
		want bool
	}{
		{"users", "usres", true},       // A swap is one edit, not two.
		{"users", "user", true},        // A letter is dropped.
		{"zorbex", "zobrex", true},     // Made-up words, so the spell check of the linter leaves them alone.
		{"customers", "custmer", true}, // Two edits in nine letters.
		{"api", "app", true},           // One edit in three letters.
		{"v1", "v2", false},            // One edit in two letters is not a typo.
		{"me", "my", false},
		{"a", "b", false},
		{"orders", "users", false},
		{"users", "posts", false},
		{"health", "healthcheck-and-a-lot-more", false},
	}
	for _, tt := range tests {
		if got := isTypo([]rune(tt.a), []rune(tt.b)); got != tt.want {
			t.Errorf("isTypo(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
		if got := isTypo([]rune(tt.b), []rune(tt.a)); got != tt.want {
			t.Errorf("isTypo(%q, %q) = %v, want %v: the measure is symmetric", tt.b, tt.a, got, tt.want)
		}
	}
}
