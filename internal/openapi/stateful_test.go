package openapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
)

// statefulFixtures lists the fixtures with one spec for each row of the table of shapes that
// a stateful resource comes in. It also lists the specs that came before them, and the
// order-management spec (orders).
var statefulFixtures = []string{
	"stateful-lists", "stateful-items", "stateful-keys", "stateful-paths", "stateful-creates",
	"stateful-updates", "stateful-deletes", "stateful-schemas", "stateful-pages", "stateful-hatches",
	"stateful-nested", "stateful-number-keys", "stateful-sorts", "orders", "todo-params", "todo-statuses",
	"petstore3", "features30", "features31", "features32", "shop", "keywords", "collisions",
	"errors-shared", "errors-default", "callbacks",
}

// TestStatefulImportWalksAndIsNeverWorse imports each fixture twice, stateless and stateful.
// It holds the stateful mock to three things. First, liar check finds nothing in it. Second,
// each stateful resource walks through create, read, list, update, read, delete and a read
// that is a 404, and every response is held to the spec. Third, no operation that answered
// a declared response stateless fails when stateful, given the same requests in the same
// order.
func TestStatefulImportWalksAndIsNeverWorse(t *testing.T) {
	t.Parallel()
	for _, fixture := range statefulFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, fixture)))
			if err != nil {
				t.Fatal(err)
			}
			spec := parseFixture(t, rel)
			stateful, problems, err := serveSpec(spec, Options{}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range problems {
				t.Errorf("liar check: %s", p)
			}
			walks := walk(stateful)
			if len(walks) != len(stateful.plan.stores) {
				t.Errorf("%d walks for %d stateful resources", len(walks), len(stateful.plan.stores))
			}
			for _, w := range walks {
				t.Logf("walk of %s: %s", w.resource, strings.Join(w.steps, ", "))
				if len(w.steps) < 2 {
					t.Errorf("walk of %s took %d steps: %v", w.resource, len(w.steps), w.steps)
				}
				for _, p := range w.problems {
					t.Errorf("walk of %s: %s\n  steps: %s", w.resource, p, strings.Join(w.steps, ", "))
				}
			}
			fresh, _, err := serveSpec(spec, Options{}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			stateless, _, err := serveSpec(spec, Options{Stateless: true}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			worse, compared, notCompared, seeded := neverWorse(stateless, fresh)
			for _, p := range worse {
				t.Error(p)
			}
			for _, p := range notCompared {
				t.Errorf("not compared: %s", p)
			}
			for _, p := range seeded {
				t.Errorf("worse where data/ breaks its schema: %s", p)
			}
			if compared == 0 {
				t.Error("no operation was compared")
			}
		})
	}
}

// TestReportGolden holds the recognition report to report.txt in each fixture's folder. liar
// import prints the report and writes it into the router's header. The report has a line for
// each stateful resource, then a line for each operation left stateless, with the reason. It
// is part of import's documented output. Run with -update to accept a change, then read the
// diff.
func TestReportGolden(t *testing.T) {
	t.Parallel()
	for _, fixture := range statefulFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(fixtures, fixture)
			got := strings.Join(generateFixture(t, specFile(t, dir), Options{}).Report.Lines(), "\n") + "\n"
			path := filepath.Join(dir, "report.txt")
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
				t.Errorf("report differs from %s (run go test -update and read the diff):\n%s", path, got)
			}
		})
	}
	t.Run("stateless", func(t *testing.T) {
		t.Parallel()
		res := generateFixture(t, specFile(t, filepath.Join(fixtures, "petstore3")), Options{Stateless: true})
		want := []string{
			"stateful import is off (--stateless): no operation keeps what a client writes",
			"31 TODO(liar) marks; to list them, run grep -rn 'TODO(liar)' .",
		}
		if got := res.Report.Lines(); !slices.Equal(got, want) {
			t.Errorf("report = %q, want %q", got, want)
		}
		for path, b := range res.Files {
			if strings.Contains(string(b), "liar/store.libsonnet") || strings.Contains(string(b), "store::") {
				t.Errorf("%s reads or declares the store under --stateless", path)
			}
		}
	})
}

// TestStatefulMockIsDeterministic walks each fixture's stateful mock twice, each time from a
// fresh import. It holds the two walks to the same answers, byte for byte. The same requests
// in the same order give the same bytes, including a minted id or a uuid.
func TestStatefulMockIsDeterministic(t *testing.T) {
	t.Parallel()
	for _, fixture := range statefulFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, fixture)))
			if err != nil {
				t.Fatal(err)
			}
			var runs [2][]walkOutcome
			for i := range runs {
				s, _, err := serveSpec(parseFixture(t, rel), Options{}, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				runs[i] = walk(s)
			}
			for i := range runs[0] {
				if !slices.Equal(runs[0][i].answers, runs[1][i].answers) {
					t.Errorf("walk of %s answered\n%s\nthen\n%s", runs[0][i].resource, strings.Join(runs[0][i].answers, "\n"), strings.Join(runs[1][i].answers, "\n"))
				}
			}
		})
	}
}

// TestCreateStampsOneInstant creates a record under --clock real, which reads the machine's
// clock on every call. It holds the stamp that the create answered to the stamp that a read
// of the record gives. The create reads the clock once, for the answer and the record stored
// alike.
func TestCreateStampsOneInstant(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fixture, target, body, field string
	}{
		{"orders", "/orders", `{"customer_id":2,"lines":[{"product_id":1,"quantity":2}]}`, "placed_at"},
		{"stateful-nested", "/baskets", `{"items":[{"sku":"a-1","quantity":1}]}`, "createdAt"},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, tt.fixture)))
			if err != nil {
				t.Fatal(err)
			}
			s, _, err := serveSpecAt(parseFixture(t, rel), Options{}, t.TempDir(), eval.RealClock())
			if err != nil {
				t.Fatal(err)
			}
			created := s.do("POST", tt.target, json.RawMessage(tt.body), nil)
			if created.status != 201 {
				t.Fatalf("POST %s answered %d: %s", tt.target, created.status, created.body)
			}
			at := strings.TrimPrefix(created.header.Get("Location"), s.plan.base)
			read := s.do("GET", at, nil, nil)
			if read.status != 200 {
				t.Fatalf("GET %s answered %d: %s", at, read.status, read.body)
			}
			answered, stored := obj(created.json())[tt.field], obj(read.json())[tt.field]
			if answered == nil || answered != stored {
				t.Errorf("POST %s answered %s %v, and GET %s %v", tt.target, tt.field, answered, at, stored)
			}
		})
	}
}

// TestNumberKeysAreReadAsNumbers serves a mock whose operations declare no parameter for a
// key that is a number, so only the create reads the path segment. Two requests cover it: a
// replace that creates the gauge its key names, and a create below a station. Each must store
// the segment as the number it is, not as the string the router matched.
func TestNumberKeysAreReadAsNumbers(t *testing.T) {
	t.Parallel()
	s, _, err := serveSpec(parseFixture(t, "stateful-number-keys/openapi.yaml"), Options{}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, method, target string
		body                 any
		status               int
		field                string
		want                 any
	}{
		{"a replace creates the gauge its key names", "PUT", "/gauges/7", map[string]any{"label": "tank"}, 201, "id", 7.0},
		{"a create takes its station from the path", "POST", "/stations/3/readings", map[string]any{"value": 1.5}, 201, "stationId", 3.0},
		{"a fraction is a number too", "POST", "/stations/2.5/readings", map[string]any{"value": 1.5}, 201, "stationId", 2.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ans := s.do(tt.method, tt.target, tt.body, nil)
			if ans.status != tt.status {
				t.Fatalf("%s %s answered %d, want %d: %s", tt.method, tt.target, ans.status, tt.status, ans.body)
			}
			if got := obj(ans.json())[tt.field]; got != tt.want {
				t.Errorf("%s %s answered %s = %#v, want %#v", tt.method, tt.target, tt.field, got, tt.want)
			}
		})
	}
}
