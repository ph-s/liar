package jsonpatch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestApply checks Apply against Appendix A of RFC 6902 and against the edges of
// §4 and §5 beside it. It uses every example except A.13. No decoded document
// can carry the duplicate "op" member of A.13.
func TestApply(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("testdata", "rfc6902.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string `json:"name"`
		Doc     any    `json:"doc"`
		Patch   any    `json:"patch"`
		Want    any    `json:"want"`
		WantErr string `json:"wantErr"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tt := range cases {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()
			before, _ := json.Marshal(tt.Doc)
			got, err := Apply(tt.Doc, tt.Patch)
			if after, _ := json.Marshal(tt.Doc); string(after) != string(before) {
				t.Errorf("the document handed in changed: %s, was %s", after, before)
			}
			if tt.WantErr != "" {
				if err == nil || err.Error() != tt.WantErr {
					t.Fatalf("error = %v, want %q", err, tt.WantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.Want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(tt.Want)
				t.Errorf("got %s, want %s", g, w)
			}
		})
	}
}
