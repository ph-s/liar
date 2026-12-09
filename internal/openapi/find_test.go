package openapi

import (
	"slices"
	"testing"
)

// TestSpecsIn checks that SpecsIn names what liar import reads: a 3.0, 3.1 or 3.2 document in
// YAML or JSON. It must name nothing that liar import would refuse. That includes Swagger 2,
// a later version, a JSON file of data, a spec under another extension, a file that does not
// decode, and a spec in a folder below.
func TestSpecsIn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		dir  string
		want []string
	}{
		{"testdata/found", []string{"api.yaml", "b.json"}},
		{"testdata/found/nested", []string{"inner.yaml"}},
		{"testdata/no-such-folder", nil},
	}
	for _, tt := range tests {
		t.Run(tt.dir, func(t *testing.T) {
			t.Parallel()
			if got := SpecsIn(tt.dir); !slices.Equal(got, tt.want) {
				t.Errorf("SpecsIn(%q) = %q, want %q", tt.dir, got, tt.want)
			}
		})
	}
}
