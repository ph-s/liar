package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/go-jsonnet/formatter"
)

// Options shape what Generate writes.
//
// There is no option to answer a request that breaks its schema with the violations. Instead,
// each operation's table, handed to http.answer, takes showViolations: true, which a user adds
// in their mock where they want it. It is a field of the operation, not one switch for the
// mock. A switch would be a table that every route file imports, written only to be edited,
// where a route written by hand has none. The mock answers what the spec says the API answers.
// The violations are in `liar serve -v` and the MCP log tool. Their wording comes partly from
// the JSON Schema library, so a flag that promised them in the answer would promise what an
// upgrade of that library changes. Rejected: a flag that writes the local as true, with a
// Problem Details body and a violations member.
type Options struct {
	// Source is the spec's file name, for the comment in the router's header.
	Source string
	// From is the URL that the spec was fetched from, for the same comment. It is "" for a
	// file.
	From string
	// Stateless makes no resource stateful. Every operation answers as the spec alone says,
	// and the mock keeps nothing that a client writes.
	Stateless bool
}

// Result holds the files of the mock, by slash-separated path, what was left out of it, and
// the report of what became stateful and what did not.
type Result struct {
	Files    map[string][]byte
	Warnings []Warning
	Report   Report
	// Elements are every element of the spec, including the ones the mock cannot serve.
	// liar test --coverage counts them.
	Elements []Element
	// Base is the path that every route is served under, or "" for /. A request to an
	// element's Pattern starts with it.
	Base string
	// Tests are the tests that liar import proposes, by their tests/ file. liar import writes
	// the tests that the mock it generated answers as they say.
	Tests map[string][]Test
}

// Generate returns the files of the mock for spec. analyze decides the mock, emit writes its
// Jsonnet, and render formats the Jsonnet and encodes the JSON files.
func Generate(spec *Spec, opts Options) (*Result, error) {
	plan, warnings, err := analyze(spec, opts)
	if err != nil {
		return nil, err
	}
	text, err := emit(plan, opts)
	if err != nil {
		return nil, err
	}
	files, err := render(plan, text)
	if err != nil {
		return nil, err
	}
	tests := plan.seedTests()
	maps.Copy(tests, plan.exampleTests())
	return &Result{Files: files, Warnings: warnings, Report: plan.report, Elements: plan.elements, Base: plan.base, Tests: tests}, nil
}

// render formats each Jsonnet file and encodes each JSON file: the schema/ and data/ files,
// and lib/bundles.json if there are bundles.
func render(p *Plan, text map[string]string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for path, t := range text {
		formatted, err := formatter.Format(path, t, formatter.DefaultOptions())
		if err != nil {
			return nil, fmt.Errorf("internal error: generated %s does not parse: %w\n%s", path, err, t)
		}
		out[path] = []byte(formatted)
	}
	jsonFiles := map[string]any{}
	for stem, s := range p.schemas {
		jsonFiles["schema/"+stem+".json"] = s
	}
	// Write one plain JSON array for each model, not fixtures for each operation. A
	// record then exists for a list and a lookup alike, and writing one needs no
	// knowledge of the model's constructor.
	for _, d := range p.data {
		jsonFiles["data/"+d.model.stem+".json"] = d.records
	}
	if len(p.bundled) > 0 {
		jsonFiles["lib/bundles.json"] = p.bundled
	}
	for path, v := range jsonFiles {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out[path] = buf.Bytes()
	}
	return out, nil
}

func sortModelsByStem(ms []*model) {
	slices.SortFunc(ms, func(x, y *model) int { return strings.Compare(x.stem, y.stem) })
}
