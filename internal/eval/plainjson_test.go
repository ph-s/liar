package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// TestPlainJSONRouter checks that a top-level file named .json, in any case, is
// held to strict JSON at load. The error names the file, line and column. The
// same Jsonnet in a .jsonnet file evaluates.
func TestPlainJSONRouter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file string
		want string // the error after the path; "" is a file that loads and evaluates to json
		json string
	}{
		{file: "object.json", json: `{"/posts":{"body":[{"id":1}]}}`},
		{file: "array.json", json: `[1,"two",{"three":3}]`},
		{file: "code.jsonnet", json: `{"a":1}`},
		{file: "comment.json", want: ":1:1: not plain JSON: invalid character '/' looking for beginning of value"},
		{file: "hash-comment.json", want: ":4:1: not plain JSON: invalid character '#' after top-level value"},
		{file: "local.json", want: ":1:1: not plain JSON: invalid character 'l' looking for beginning of value"},
		{file: "function.json", want: ":2:9: not plain JSON: invalid character 'u' in literal false (expecting 'a')"},
		{file: "import.json", want: ":2:8: not plain JSON: invalid character 'i' looking for beginning of value"},
		{file: "trailing-comma.json", want: ":1:9: not plain JSON: invalid character '}' looking for beginning of object key string"},
		{file: "unquoted-key.json", want: ":1:2: not plain JSON: invalid character 'a' looking for beginning of object key string"},
		{file: "upper-case.JSON", want: ":1:2: not plain JSON: invalid character 'a' looking for beginning of object key string"},
		{file: "empty.json", want: ":1:1: not plain JSON: unexpected end of JSON input"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			path := testutil.Root(t, filepath.Join("testdata/plainjson", tt.file))
			v, err := New(Options{RouterPath: path})
			if tt.want != "" {
				if _, ok := errors.AsType[*FileError](err); !ok {
					t.Fatalf("New() error = %v (%T), want a *FileError", err, err)
				}
				if got := err.Error(); !strings.HasPrefix(got, path+tt.want) || !strings.HasSuffix(got, "to write Jsonnet, rename the file to .jsonnet") {
					t.Fatalf("New() error = %q, want it to start %q and name the way out", got, path+tt.want)
				}
				return
			}
			if err != nil {
				t.Fatalf("New(): %v", err)
			}
			got, err := v.EvaluateWith(context.Background(), nil)
			if err != nil {
				t.Fatalf("EvaluateWith(): %v", err)
			}
			var flat bytes.Buffer
			if err := json.Compact(&flat, got); err != nil {
				t.Fatalf("EvaluateWith() = %s, not JSON: %v", got, err)
			}
			if flat.String() != tt.json {
				t.Fatalf("EvaluateWith() = %s, want %s", got, tt.json)
			}
		})
	}
}

// TestPlainJSONRouterSwappedAfterNew checks that the check in New is not the
// only one. If liar.json is replaced with Jsonnet between New and the read
// that an evaluation makes, that read refuses it. The code in the file never
// runs.
func TestPlainJSONRouterSwappedAfterNew(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "liar.json")
	testutil.WriteFile(t, path, `{"a": 1}`)
	v, err := New(Options{RouterPath: path})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	testutil.WriteFile(t, path, `{"a": error "this ran"}`)
	_, err = v.EvaluateWith(context.Background(), nil)
	if err == nil {
		t.Fatal("EvaluateWith() succeeded on a liar.json holding Jsonnet, want an error")
	}
	if got := err.Error(); !strings.Contains(got, path+":1:7: not plain JSON") || strings.Contains(got, "this ran") {
		t.Fatalf("EvaluateWith() error = %q, want the plain-JSON refusal and not the code's own error", got)
	}
}
