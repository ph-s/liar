package openapi

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// elementFixtures are the fixtures whose elements elements.txt holds. Between them, they have
// every kind of element, served and not served.
var elementFixtures = []string{
	"petstore3", "features30", "features31", "features32", "keywords", "callbacks",
	"todo-statuses", "todo-params", "stateful-pages", "stateful-sorts", "orders",
}

// elementLines returns the text of elements.txt. It has an entry for each element, with the
// element's id, where the spec declares it, the file that covers it, and what shows it or why
// liar cannot serve it.
func elementLines(els []Element) string {
	var b strings.Builder
	for _, e := range els {
		fmt.Fprintf(&b, "%s\n  at %s (line %d)\n", e.ID(), e.Pointer, e.Line)
		if e.Unserved != "" {
			fmt.Fprintf(&b, "  unserved: %s\n", e.Unserved)
			continue
		}
		fmt.Fprintf(&b, "  in %s: %s\n", e.File, e.Need)
	}
	return b.String()
}

// TestElementsGolden holds the elements that liar import lists for each fixture to elements.txt
// in the fixture's folder. Run it with -update to accept a change, then read the diff.
func TestElementsGolden(t *testing.T) {
	t.Parallel()
	for _, fixture := range elementFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(fixtures, fixture)
			got := elementLines(generateFixture(t, specFile(t, dir), Options{}).Elements)
			path := filepath.Join(dir, "elements.txt")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("elements differ from %s (run go test -update and read the diff):\n%s", path, got)
			}
		})
	}
}

// TestEveryElementSaysWhereAndWhat holds each element of every fixture to what liar test
// --coverage prints about it: a line of the spec, and either a file and what shows it, or why
// it is unserved. An agent cannot act on an element that says neither.
func TestEveryElementSaysWhereAndWhat(t *testing.T) {
	t.Parallel()
	kinds := map[ElementKind]bool{}
	for _, fixture := range elementFixtures {
		for _, e := range generateFixture(t, specFile(t, filepath.Join(fixtures, fixture)), Options{}).Elements {
			kinds[e.Kind] = true
			if e.Line == 0 {
				t.Errorf("%s: %s: at %s, which names no line of the spec", fixture, e.ID(), e.Pointer)
			}
			if e.Unserved == "" && (e.File == "" || e.Need == "") {
				t.Errorf("%s: %s: served, but names no file (%q) or need (%q)", fixture, e.ID(), e.File, e.Need)
			}
		}
	}
	for _, k := range []ElementKind{KindOperation, KindResponse, KindBody, KindParameter, KindSecurity, KindVariation, KindRelation, KindList, KindCallback, KindWebhook, KindLink} {
		if !kinds[k] {
			t.Errorf("no fixture has an element of kind %q", k)
		}
	}
}

// TestXLiarRefNamesARelation holds x-liar-ref to what it says. A field that it names is a
// relation, and a checked reference to a record that must exist. A value of false removes a
// relation that the names would give. A value that names no model with records is a warning
// and nothing else.
func TestXLiarRefNamesARelation(t *testing.T) {
	t.Parallel()
	spec := specFile(t, filepath.Join(fixtures, "named-refs"))
	res := generateFixture(t, spec, Options{})
	relations := map[string]string{}
	for _, e := range res.Elements {
		if e.Kind == KindRelation {
			relations[e.Op+"."+e.Name] = e.Need
		}
	}
	want := map[string]string{"Order.owner": "a record of Order whose owner names a record of User by its username, that record first"}
	if !maps.Equal(relations, want) {
		t.Errorf("relations = %v, want %v", relations, want)
	}
	var warned []string
	for _, w := range res.Warnings {
		warned = append(warned, w.String())
	}
	if !slices.Contains(warned, "Order.vet: x-liar-ref names Vet, which is no model with records in data/") {
		t.Errorf("warnings = %q, want the one naming Vet", warned)
	}

	data, err := os.ReadFile(spec)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	_, problems, err := serveSpec(parsed, Options{}, t.TempDir(), edit{path: "data/Order.json", change: func(s string) string {
		return strings.Replace(s, `"owner": "ada"`, `"owner": "bo"`, 1)
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, "owner") }) {
		t.Errorf("a record whose owner names no User is not reported: %q", problems)
	}
}
