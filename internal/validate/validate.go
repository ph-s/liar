package validate

import (
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// Schema is a compiled, resolved JSON Schema. It can validate any number of
// instances.
type Schema struct {
	resolved *jsonschema.Resolved
	// ids holds the root $defs entries that have an $id, keyed by that $id
	// (see walker.ids).
	ids map[string]*jsonschema.Schema
}

// nativeBaseURI is the base URI against which a schema from a Jsonnet value is
// resolved. It never reaches the filesystem. No Loader is registered, so a $ref
// that needs one is an error and not a read. Resolve still requires some
// absolute base to resolve a relative $id against, and a schema written inline
// has no file to take one from.
const nativeBaseURI = "file:///liar/native/validate"

// CompileValue compiles and resolves a schema that is already a decoded JSON
// value (map[string]any and friends), not a file. A router that imports a .json
// schema is in this case. By the time std.native('validate') is called,
// Jsonnet holds the schema as a value and there is no path left to read.
func CompileValue(v any) (*Schema, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("schema is not JSON: %v", err)
	}
	var sch jsonschema.Schema
	if err := json.Unmarshal(data, &sch); err != nil {
		return nil, err
	}
	resolved, err := sch.Resolve(&jsonschema.ResolveOptions{BaseURI: nativeBaseURI})
	if err != nil {
		return nil, err
	}
	ids := map[string]*jsonschema.Schema{}
	for _, def := range resolved.Schema().Defs {
		if def != nil && def.ID != "" {
			ids[def.ID] = def
		}
	}
	return &Schema{resolved: resolved, ids: ids}, nil
}
