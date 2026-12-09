package router

import (
	"slices"
	"testing"
)

// TestWarnings tests the warnings that a table carries. An Express habit gets a
// warning that names the fix. Everything else that a router may legitimately
// write gets no warning.
func TestWarnings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		router string
		want   []string
	}{
		{
			name:   "an Express parameter, an Express splat and two miscased methods",
			router: "express.jsonnet",
			want: []string{
				`route "/v1.0/a:b/{rest}/*": segment "*" is Express syntax and matches literally here; write "/v1.0/a:b/{rest}/{rest2...}" instead`,
				`route "/f/*": segment "*" is Express syntax and matches literally here; write "/f/{rest...}" instead`,
				`route "/u/:id": segment ":id" is Express syntax and matches literally here; write "/u/{id}" instead`,
				`route "/u/:id": method "get" is matched exactly, so a GET request never reaches it; if the API has no method named "get", write "GET" instead`,
				`route "/orders": method "Post" is matched exactly, so a POST request never reaches it; if the API has no method named "Post", write "POST" instead`,
			},
		},
		{"liar's own syntax warns about nothing", "valid.jsonnet", nil},
		{"nor do ten uppercase methods on one pattern", "methods.jsonnet", nil},
		{"nor does a wildcard beside a parameter", "precedence.jsonnet", nil},
		{"an empty router has nothing to warn about", "empty.jsonnet", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table, err := loadFixture(t, tt.router)
			if err != nil {
				t.Fatalf("Load(%s): %v", tt.router, err)
			}
			if got := table.Warnings(); !slices.Equal(got, tt.want) {
				t.Errorf("Warnings() =\n%s\nwant\n%s", join(got), join(tt.want))
			}
		})
	}
}

// TestWarningSuggestionsLoad tests that every suggested pattern loads. A suggestion
// that the router rejects would send the reader straight into a load error.
func TestWarningSuggestionsLoad(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		pattern string
		want    string
	}{
		{"a parameter", "/u/:id", "/u/{id}"},
		{"an optional parameter keeps its name", "/u/:id?", "/u/{id}"},
		{"a parameter with a pattern keeps its name", `/u/:id(\d+)`, "/u/{id}"},
		{"a nameless parameter is named", "/u/:", ""},
		{"a final splat is a wildcard", "/f/*", "/f/{rest...}"},
		{"Express 5 names its splat", "/f/*path", "/f/{path...}"},
		{"a splat that is not final cannot be a wildcard", "/f/*/meta", "/f/{rest}/meta"},
		{"a name already bound is not reused", "/u/{id}/:id", "/u/{id}/{id2}"},
		{"every Express segment is fixed at once", "/:a/:b", "/{a}/{b}"},
		{"a literal that merely contains the markers", "/v1.0/a:b/c*d", ""},
		{"liar's own syntax", "/users/{id}/{rest...}", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pat, err := ParsePattern(tt.pattern)
			if err != nil {
				t.Fatalf("ParsePattern(%q): %v", tt.pattern, err)
			}
			found, fixed := expressSegments(pat)
			if fixed != tt.want {
				t.Fatalf("expressSegments(%q) = %q, want %q", tt.pattern, fixed, tt.want)
			}
			if tt.want == "" {
				if found != nil {
					t.Fatalf("expressSegments(%q) found %v with no fix to suggest", tt.pattern, found)
				}
				return
			}
			if _, err := ParsePattern(fixed); err != nil {
				t.Fatalf("the pattern suggested for %q does not load: %v", tt.pattern, err)
			}
		})
	}
}

func join(lines []string) string {
	if len(lines) == 0 {
		return "  (none)"
	}
	out := ""
	for _, l := range lines {
		out += "  " + l + "\n"
	}
	return out
}

// TestWithWarnings tests that the warnings from a check come after the warnings
// of the routes. It also tests that adding them leaves the original table as it
// was.
func TestWithWarnings(t *testing.T) {
	t.Parallel()
	table, err := loadFixture(t, "express.jsonnet")
	if err != nil {
		t.Fatal(err)
	}
	own := table.Warnings()
	extra := []string{"data/Pet.json[0].staus: not a field of Pet"}
	got := table.WithWarnings(extra).Warnings()
	if want := append(slices.Clone(own), extra...); !slices.Equal(got, want) {
		t.Errorf("WithWarnings(...).Warnings() =\n%s\nwant\n%s", join(got), join(want))
	}
	if !slices.Equal(table.Warnings(), own) {
		t.Errorf("WithWarnings changed the table it was called on")
	}
	if table.WithWarnings(nil) != table {
		t.Errorf("WithWarnings(nil) built a new table")
	}
}
