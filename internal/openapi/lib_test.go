package openapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// evalFile evaluates path as liar does, with every native function that a route has. With
// -update, it writes the result to want.
func evalFile(t *testing.T, path, want string) {
	t.Helper()
	vm, err := eval.New(eval.Options{RouterPath: path})
	if err != nil {
		t.Fatal(err)
	}
	got, err := vm.EvaluateWith(context.Background(), nil)
	if err != nil {
		t.Fatalf("evaluating %s: %v", path, err)
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	indented.WriteString("\n")
	if *update {
		if err := os.WriteFile(want, indented.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wantBytes, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(indented.Bytes(), wantBytes) {
		t.Errorf("%s evaluates to\n%s\nwant (%s)\n%s", path, indented.Bytes(), want, wantBytes)
	}
}

// TestCheckLibrary checks lib/check.libsonnet. As the file stands, it checks no data and finds
// nothing. With the tables that the generator writes for a fixture, and data/ files that break
// each rule, it names each problem once.
func TestCheckLibrary(t *testing.T) {
	t.Parallel()
	lib := filepath.Join(fixtures, "lib")
	t.Run("the embedded file as it stands", func(t *testing.T) {
		dir := t.TempDir()
		testutil.WriteFile(t, filepath.Join(dir, "check.libsonnet"), checkSource)
		evalFile(t, filepath.Join(dir, "check.libsonnet"), filepath.Join(lib, "check-nothing.json"))
	})
	tests := []struct {
		name    string
		fixture string
		data    string // the folder under lib/ whose files replace those of data/
		want    string
	}{
		{"petstore3: a field, a key, a type, a reference and a format", "petstore3", "check-data", "check-problems.json"},
		{"references: a list of ids, the same model, inline objects and a oneOf model", "references", "check-references", "check-references.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			res := generateFixture(t, specFile(t, filepath.Join(fixtures, tt.fixture)), Options{})
			for p, b := range res.Files {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), string(b))
			}
			for name, b := range testutil.ReadTree(t, filepath.Join(lib, tt.data)) {
				testutil.WriteFile(t, filepath.Join(dir, "data", name), string(b))
			}
			evalFile(t, filepath.Join(dir, "lib", "check.libsonnet"), filepath.Join(lib, tt.want))
		})
	}
}

// TestCheckReportsTheSameEveryRun checks that a record with several bad fields under allOf and
// anyOf gets the same report on every run. The JSON Schema library names the first failing
// property of a Go map, and that is a different property each time. So the check must report
// each part itself. The test holds the first evaluation to the golden file and the other
// evaluations to the first.
func TestCheckReportsTheSameEveryRun(t *testing.T) {
	t.Parallel()
	const runs = 10
	lib := filepath.Join(fixtures, "lib")
	dir := t.TempDir()
	res := generateFixture(t, specFile(t, filepath.Join(fixtures, "combined")), Options{})
	for p, b := range res.Files {
		testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), string(b))
	}
	for name, b := range testutil.ReadTree(t, filepath.Join(lib, "check-combined")) {
		testutil.WriteFile(t, filepath.Join(dir, "data", name), string(b))
	}
	for range runs {
		evalFile(t, filepath.Join(dir, "lib", "check.libsonnet"), filepath.Join(lib, "check-combined.json"))
	}
}

// TestGeneratedValuesHoldTheirSchemas checks that every value a fresh import draws holds the
// schema that it is drawn for. That covers the new() of each model, each alternative that a
// discriminator chooses, and every record in data/. The check then finds nothing wrong with
// the records.
func TestGeneratedValuesHoldTheirSchemas(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{"petstore3", "features30", "features31", "features32", "shop", "collisions", "keywords", "references"} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			spec := parseFixture(t, filepath.Join(fixture, filepath.Base(specFile(t, filepath.Join(fixtures, fixture)))))
			p, _, err := analyze(spec, Options{})
			if err != nil {
				t.Fatal(err)
			}
			res, err := Generate(spec, Options{Source: "spec"})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for path, b := range res.Files {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(path)), string(b))
			}
			// This is ignoring as lib/schemas.libsonnet holds it. The mock has it only where a route
			// calls it.
			testutil.WriteFile(t, filepath.Join(dir, "ignoring.libsonnet"), schemaKeywords+"{\n"+ignoringMember+"}\n")
			var b strings.Builder
			b.WriteString("local schemas = import 'ignoring.libsonnet';\nlocal validate = (import 'liar/schema.libsonnet').validate;\n{\n")
			for _, m := range p.models {
				defs := []string{fmt.Sprintf("%s: import %s", literal(m.stem+".json"), literal("schema/"+m.stem+".json"))}
				for _, d := range closureOf(p, m.stem) {
					defs = append(defs, fmt.Sprintf("%s: import %s", literal(d+".json"), literal("schema/"+d+".json")))
				}
				schema := fmt.Sprintf("schemas.ignoring({ '$ref': %s, '$defs': { %s } }, 'writeOnly')", literal("#/$defs/"+m.stem+".json"), strings.Join(defs, ", "))
				fmt.Fprintf(&b, "%s: validate(%s, (import %s).new()),\n", literal(m.name), schema, literal("model/"+m.stem+".libsonnet"))
				for _, c := range m.choices {
					fmt.Fprintf(&b, "%s: validate(%s, (import %s).new({ %s: %s })),\n",
						literal(m.name+" as "+c.is), schema, literal("model/"+m.stem+".libsonnet"), literal(m.choose), literal(c.is))
				}
			}
			b.WriteString("checks: import 'lib/check.libsonnet',\n}\n")
			testutil.WriteFile(t, filepath.Join(dir, "values.jsonnet"), b.String())
			vm, err := eval.New(eval.Options{RouterPath: filepath.Join(dir, "values.jsonnet")})
			if err != nil {
				t.Fatal(err)
			}
			got, err := vm.EvaluateWith(context.Background(), nil)
			if err != nil {
				t.Fatalf("evaluating every model: %v", err)
			}
			var problems map[string][]string
			if err := json.Unmarshal(got, &problems); err != nil {
				t.Fatal(err)
			}
			for _, name := range slices.Sorted(maps.Keys(problems)) {
				if len(problems[name]) > 0 {
					t.Errorf("%s: %q", name, problems[name])
				}
			}
		})
	}
}

// closureOf returns every schema/ file that stem reaches through $ref, as a route bundles
// them.
func closureOf(p *Plan, stem string) []string {
	seen := map[string]bool{stem: true}
	queue := []string{stem}
	var out []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ref := range refsIn(p.schemas[cur]) {
			dep := strings.TrimSuffix(strings.SplitN(ref, "#", 2)[0], ".json")
			if _, ok := p.schemas[dep]; ok && !seen[dep] {
				seen[dep] = true
				out = append(out, dep)
				queue = append(queue, dep)
			}
		}
	}
	slices.Sort(out)
	return out
}
