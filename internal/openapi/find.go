package openapi

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxFound is the size of the largest file that SpecsIn reads. A spec is rarely larger than a
// few megabytes. A larger .json file beside a router is far more likely to be data.
const maxFound = 16 << 20

// SpecsIn returns the names of the files directly in dir that liar import would read. Each is
// a .yaml, .yml or .json file whose top level declares OpenAPI 3.0, 3.1 or 3.2. The names are
// base names, sorted. A file that cannot be read or decoded is not in the list. If dir does
// not exist, that is not an error, because the answer is only ever a suggestion.
//
// A spec in dir's spec/ folder is not named. liar import keeps the spec of a mock it wrote
// there, where liar test --coverage reads it, so a bare liar init in that mock's folder would
// suggest importing a mock that exists. The alternative, naming spec/ too, helps only where a
// spec was put in spec/ by hand before any import.
func SpecsIn(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".yaml", ".yml", ".json":
		default:
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxFound {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		doc, err := decode(data)
		if err != nil {
			continue
		}
		if root, ok := doc.(map[string]any); ok {
			if _, err := readsVersion(root); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	slices.Sort(out)
	return out
}
