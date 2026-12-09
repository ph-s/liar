package openapi

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// TestExampleTestsSendEachRequestExample checks that liar import proposes one example
// test for each request example, in each form that a spec gives one. Each test goes to
// the same path as a seed test and expects the default answer of the operation. The
// example that its schema refuses is proposed too. The import drops it after the mock has
// answered it.
func TestExampleTestsSendEachRequestExample(t *testing.T) {
	t.Parallel()
	res := generateFixture(t, specFile(t, filepath.Join(fixtures, "request-examples")), Options{})
	if _, ok := res.Tests["tests/notes"+SeedSuffix]; !ok {
		t.Errorf("no seed tests in tests/notes%s; files: %v", SeedSuffix, slices.Sorted(maps.Keys(res.Tests)))
	}
	got := map[string]Step{}
	for _, c := range res.Tests["tests/notes"+ExampleSuffix] {
		if len(c.Steps) != 1 {
			t.Fatalf("test %q has %d steps, want 1", c.Name, len(c.Steps))
		}
		got[c.Name] = c.Steps[0]
	}
	tests := []struct {
		name         string
		method, path string
		body         string
		status       int
	}{
		{"POST /notes with the example short answers 201", "POST", "/notes", `{"text":"hello"}`, 201},
		{"POST /notes with the example serialized answers 201", "POST", "/notes", `{"text":"from the wire"}`, 201},
		{"POST /notes with the example empty answers 201", "POST", "/notes", `{"text":""}`, 201},
		{"PUT /notes/{noteId} with its example answers 200", "PUT", "/notes/1", `{"text":"changed"}`, 200},
	}
	if len(got) != len(tests) {
		t.Errorf("got %d example tests, want %d: %v", len(got), len(tests), slices.Sorted(maps.Keys(got)))
	}
	for _, tt := range tests {
		st, ok := got[tt.name]
		if !ok {
			t.Errorf("no test %q", tt.name)
			continue
		}
		if st.Method != tt.method || st.Path != tt.path || string(st.Body) != tt.body || st.Status != tt.status {
			t.Errorf("%s: sends %s %s %s and wants %d; want %s %s %s and %d",
				tt.name, st.Method, st.Path, st.Body, st.Status, tt.method, tt.path, tt.body, tt.status)
		}
	}
}
