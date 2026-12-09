package router

import (
	"strings"
	"testing"
)

func TestParsePattern(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		raw     string
		want    []Segment
		wantErr string // substring; empty means no error expected
	}{
		{
			name: "root",
			raw:  "/",
			want: nil,
		},
		{
			name: "single literal",
			raw:  "/health",
			want: []Segment{{Kind: KindLiteral, Name: "health"}},
		},
		{
			name: "literal then param",
			raw:  "/users/{id}",
			want: []Segment{{Kind: KindLiteral, Name: "users"}, {Kind: KindParam, Name: "id"}},
		},
		{
			name: "literal then wildcard",
			raw:  "/files/{path...}",
			want: []Segment{{Kind: KindLiteral, Name: "files"}, {Kind: KindWildcard, Name: "path"}},
		},
		{
			name: "wildcard alone at root",
			raw:  "/{rest...}",
			want: []Segment{{Kind: KindWildcard, Name: "rest"}},
		},
		{
			name:    "missing leading slash",
			raw:     "users/{id}",
			wantErr: `must start with "/"`,
		},
		{
			name:    "empty segment from a doubled slash",
			raw:     "/a//b",
			wantErr: "empty path segment",
		},
		{
			name:    "empty segment from a trailing slash",
			raw:     "/users/",
			wantErr: "empty path segment",
		},
		{
			name:    "empty param name",
			raw:     "/a/{}",
			wantErr: "malformed parameter",
		},
		{
			name:    "unclosed param brace",
			raw:     "/a/{id",
			wantErr: "malformed parameter",
		},
		{
			name:    "param name with a hyphen",
			raw:     "/a/{my-id}",
			wantErr: "malformed parameter",
		},
		{
			name:    "wildcard not in final position",
			raw:     "/a/{rest...}/b",
			wantErr: `wildcard "{rest...}" must be the final segment`,
		},
		{
			name:    "duplicate param name",
			raw:     "/a/{id}/b/{id}",
			wantErr: `duplicate parameter "id"`,
		},
		{
			name:    "duplicate name between param and wildcard",
			raw:     "/a/{id}/{id...}",
			wantErr: `duplicate parameter "id"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParsePattern(tt.raw)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ParsePattern(%q) succeeded, want error containing %q", tt.raw, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParsePattern(%q) error = %q, want substring %q", tt.raw, err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParsePattern(%q): %v", tt.raw, err)
			}
			if got.Raw != tt.raw {
				t.Fatalf("ParsePattern(%q).Raw = %q", tt.raw, got.Raw)
			}
			if !segmentsEqual(got.Segments, tt.want) {
				t.Fatalf("ParsePattern(%q).Segments = %+v, want %+v", tt.raw, got.Segments, tt.want)
			}
		})
	}
}

func segmentsEqual(a, b []Segment) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
