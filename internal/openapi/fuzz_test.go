package openapi

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// FuzzParse feeds Parse any bytes that a user could name as a spec, in JSON or YAML. It feeds
// Generate whatever Parse accepts. Each function must return, with an error or a result. A
// file that Generate names must be a relative path inside the folder that liar import writes
// into, whatever the spec's own names were.
func FuzzParse(f *testing.F) {
	seeds, err := filepath.Glob(filepath.Join(fixtures, "*", "*.*"))
	if err != nil {
		f.Fatal(err)
	}
	top, _ := filepath.Glob(filepath.Join(fixtures, "*.yaml"))
	for _, p := range append(seeds, top...) {
		if ext := filepath.Ext(p); ext != ".yaml" && ext != ".yml" && ext != ".json" {
			continue
		}
		if strings.Contains(p, string(filepath.Separator)+"want"+string(filepath.Separator)) {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		// A spec is user input. A spec that makes liar import hang is a bug, not a slow
		// case, so the run is held to a bound well past any real one.
		done := make(chan struct{})
		go func() {
			defer close(done)
			parseAndGenerate(t, data)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("Parse and Generate did not return within 10s for %q", data)
		}
	})
}

func parseAndGenerate(t *testing.T, data []byte) {
	t.Helper()
	spec, err := Parse(data)
	if err != nil {
		if spec != nil {
			t.Errorf("Parse returned a spec with an error: %v", err)
		}
		return
	}
	res, err := Generate(spec, Options{})
	if err != nil {
		return
	}
	for p := range res.Files {
		if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || slices.Contains(strings.Split(p, "/"), "..") {
			t.Errorf("Generate names the file %q, which is not inside the folder", p)
		}
	}
}
