package openapi

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestParseReadsYAMLAsYAML12 checks that Parse reads a document as YAML 1.2. An OpenAPI
// document is YAML 1.2, and a mock must hold what its author wrote. The y, on, yes and no of
// YAML 1.1 are not booleans. A version written without quotes is read from its text, not from
// the number that it looks like.
func TestParseReadsYAMLAsYAML12(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(fixtures, "yaml", "yaml12.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if got := spec.root["openapi"]; got != "3.1" {
		t.Errorf("openapi = %#v, want the string \"3.1\" as written", got)
	}
	if got := obj(spec.root["info"])["version"]; got != "1.0" {
		t.Errorf("info.version = %#v, want the string \"1.0\" as written", got)
	}
	props := obj(obj(obj(obj(spec.root["components"])["schemas"])["Switch"])["properties"])
	if got, want := slices.Sorted(maps.Keys(props)), []string{"n", "off", "on", "y"}; !reflect.DeepEqual(got, want) {
		t.Errorf("properties = %v, want %v: y and on are keys, not true", got, want)
	}
	enum := func(name string) any { return obj(props[name])["enum"] }
	if got, want := enum("on"), []any{"yes", "no"}; !reflect.DeepEqual(got, want) {
		t.Errorf("on's enum = %#v, want %#v", got, want)
	}
	if got, want := enum("off"), []any{"on", "off"}; !reflect.DeepEqual(got, want) {
		t.Errorf("off's enum = %#v, want %#v", got, want)
	}
	if got, want := enum("n"), []any{nil}; !reflect.DeepEqual(got, want) {
		t.Errorf("n's enum = %#v, want %#v: a real null stays null", got, want)
	}
	if got := obj(props["y"])["type"]; got != "integer" {
		t.Errorf("y's type = %#v, want integer", got)
	}

	res, err := Generate(spec, Options{Source: "yaml12.yaml"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if router := string(res.Files["liar.jsonnet"]); !strings.Contains(router, "// Switches (1.0), as a mock.") {
		t.Errorf("liar.jsonnet header does not carry the version:\n%s", router)
	}
}

// TestParseYAMLAndJSONAgree checks that the same document, written as JSON and as YAML,
// parses to one tree. What a spec says then does not depend on the syntax it is written in.
func TestParseYAMLAndJSONAgree(t *testing.T) {
	t.Parallel()
	yamlDoc := "openapi: 3.0.3\ninfo: {title: t, version: 2}\npaths: {}\nx-big: 12345678901234567890\nx-f: 1.50\nx-neg: -3\nx-t: true\nx-n: ~\n"
	jsonDoc := `{"openapi":"3.0.3","info":{"title":"t","version":"2"},"paths":{},"x-big":12345678901234567890,"x-f":1.50,"x-neg":-3,"x-t":true,"x-n":null}`
	fromYAML, err := decode([]byte(yamlDoc))
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := decode([]byte(jsonDoc))
	if err != nil {
		t.Fatal(err)
	}
	y, j := fromYAML.(map[string]any), fromJSON.(map[string]any)
	// info.version is a number in the YAML text and a string in the JSON. The YAML reader
	// keeps it as the text that was written.
	if got := obj(y["info"])["version"]; got != "2" {
		t.Errorf("YAML info.version = %#v, want \"2\"", got)
	}
	for _, k := range []string{"x-big", "x-f", "x-neg", "x-t", "x-n"} {
		if !reflect.DeepEqual(y[k], j[k]) {
			t.Errorf("%s: YAML %#v (%T), JSON %#v (%T)", k, y[k], y[k], j[k], j[k])
		}
	}
}

func TestParseRefusesADuplicateKey(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(fixtures, "errors", "duplicate-key.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Parse(data)
	if err == nil || !strings.Contains(err.Error(), `line 10`) || !strings.Contains(err.Error(), `"/a"`) {
		t.Errorf("Parse error = %v, want it to name the repeated key \"/a\" and its line 10", err)
	}
}

// TestParseRefusesYAMLThatExpandsPastItsText builds a spec of about 1 MB whose aliases expand
// one response's example to 20 GB of text in fewer values than the count allows: ten 100 KB
// strings under &a0, then four levels of twelve aliases each. Parse refuses it before the
// expansion, which an import would otherwise write out until the machine ran out of memory.
func TestParseRefusesYAMLThatExpandsPastItsText(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: Laughs, version: '1'}\nx-anchors:\n  a0: &a0\n")
	long := strings.Repeat("a", 100_000)
	for range 10 {
		b.WriteString("    - " + long + "\n")
	}
	for level := 1; level <= 4; level++ {
		fmt.Fprintf(&b, "  a%d: &a%d [%s]\n", level, level, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", level-1), 12), ", "))
	}
	b.WriteString(`paths:
  /laughs:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              example: *a4
`)
	_, err := Parse([]byte(b.String()))
	if err == nil || !strings.Contains(err.Error(), "64 MiB") {
		t.Errorf("Parse error = %v, want it to refuse a document whose aliases expand past 64 MiB of text", err)
	}
}
