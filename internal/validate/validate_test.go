package validate

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	return v
}

// readSchema decodes a schema fixture into the value that
// std.native('validate') would receive for it.
func readSchema(t *testing.T, path string) any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return decode(t, string(raw))
}

func compileFile(t *testing.T, path string) *Schema {
	t.Helper()
	sch, err := CompileValue(readSchema(t, path))
	if err != nil {
		t.Fatalf("CompileValue(%s): %v", path, err)
	}
	return sch
}

// TestNoNetworkCall pins the structural property the validator rests on. No
// Loader is ever passed to Resolve. A schema with a remote $ref therefore fails
// at once and locally, and the error names the missing loader. The schema is
// not fetched. The error is the proof, because with no loader nothing can dial.
func TestNoNetworkCall(t *testing.T) {
	t.Parallel()
	schema := readSchema(t, "testdata/remote-ref.schema.json")
	_, err := CompileValue(schema)
	if err == nil {
		t.Fatal("CompileValue resolved a remote $ref with no Loader registered")
	}
	if !strings.Contains(err.Error(), "loader") {
		t.Errorf("error = %v, want it to name the missing loader", err)
	}
}
