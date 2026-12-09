package openapi

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ordersEdits returns the edits that an author makes to the order-management import
// (orders). The edits are the records a test needs in data/ and, with steps, the logic that
// the spec states in prose, written into the create's compute and refuse.
func ordersEdits(t *testing.T, steps bool) []edit {
	t.Helper()
	dir := filepath.Join(fixtures, "orders", "edited")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var edits []edit
	for _, model := range []string{"Customer", "Order", "Product"} {
		data := read("data/" + model + ".json")
		edits = append(edits, edit{"data/" + model + ".json", func(string) string { return data }})
	}
	if steps {
		compute, refuse := read("compute.txt"), read("refuse.txt")
		edits = append(edits, edit{"routes/orders.jsonnet", func(s string) string {
			s = strings.Replace(s, "local compute(rec) = rec;\n", compute, 1)
			return strings.Replace(s, "local refuse(rec) = null;\n", refuse, 1)
		}})
	}
	return edits
}

func serveOrders(t *testing.T, edits []edit) *served {
	t.Helper()
	rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, "orders")))
	if err != nil {
		t.Fatal(err)
	}
	s, problems, err := serveSpec(parseFixture(t, rel), Options{}, t.TempDir(), edits...)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("liar check: %v", problems)
	}
	return s
}

// TestOrdersMockReadsAndWritesTheRecordsItNames checks the orders import with the records a
// test needs written into data/ and nothing else changed. It reads and writes the record
// that each request names by its id. It lists the records in the order that sort asks for:
// the spec's default, -placed_at, when it asks for none, and ties by id. It also filters and
// pages them.
func TestOrdersMockReadsAndWritesTheRecordsItNames(t *testing.T) {
	t.Parallel()
	s := serveOrders(t, ordersEdits(t, false))
	sendExchanges(t, s, []exchange{
		{method: "GET", target: "/orders", wantStatus: 200, want: map[string]any{"total": 3.0, "items.#": 3.0, "items.0.id": 2.0, "items.1.id": 1.0, "items.2.id": 3.0}},
		{method: "GET", target: "/orders?sort=total_cents", wantStatus: 200, want: map[string]any{"items.0.id": 2.0, "items.1.id": 3.0, "items.2.id": 1.0}},
		{method: "GET", target: "/orders?sort=-total_cents", wantStatus: 200, want: map[string]any{"items.0.id": 1.0, "items.1.id": 2.0, "items.2.id": 3.0}},
		{method: "GET", target: "/orders?sort=id&limit=2&offset=1", wantStatus: 200, want: map[string]any{"total": 3.0, "items.#": 2.0, "items.0.id": 2.0, "items.1.id": 3.0}},
		{method: "GET", target: "/orders?customer_id=1", wantStatus: 200, want: map[string]any{"total": 2.0, "items.0.id": 1.0, "items.1.id": 3.0}},
		{method: "GET", target: "/orders?status=pending&sort=customer_id", wantStatus: 200, want: map[string]any{"total": 1.0, "items.0.id": 2.0}},
		{method: "GET", target: "/orders?sort=price", wantStatus: 400},
		{method: "GET", target: "/orders/2", wantStatus: 200, want: map[string]any{"id": 2.0, "customer_id": 2.0, "status": "pending", "total_cents": 900.0, "lines.0.product_id": 2.0}},
		{method: "PATCH", target: "/orders/2", body: `{"status":"shipped"}`, wantStatus: 200, want: map[string]any{"id": 2.0, "status": "shipped", "customer_id": 2.0, "total_cents": 900.0}},
		{method: "GET", target: "/orders/2", wantStatus: 200, want: map[string]any{"id": 2.0, "status": "shipped", "placed_at": "2024-06-01T08:00:00Z"}},
		{method: "GET", target: "/orders/1", wantStatus: 200, want: map[string]any{"id": 1.0, "status": "paid", "total_cents": 24900.0}},
		{method: "GET", target: "/orders/3", wantStatus: 200, want: map[string]any{"id": 3.0, "status": "shipped", "customer_id": 1.0}},
		{method: "PATCH", target: "/orders/9", body: `{"status":"paid"}`, wantStatus: 404},
		{method: "POST", target: "/orders", body: `{"customer_id":2,"lines":[{"product_id":1,"quantity":2}]}`, wantStatus: 201, wantHeaders: map[string]string{"Location": "/orders/4"}, want: map[string]any{"id": 4.0, "customer_id": 2.0, "lines.0.quantity": 2.0}},
		{method: "GET", target: "/orders/4", wantStatus: 200, want: map[string]any{"id": 4.0, "customer_id": 2.0, "lines.0.product_id": 1.0}},
		{method: "GET", target: "/orders?customer_id=2&sort=id", wantStatus: 200, want: map[string]any{"total": 2.0, "items.0.id": 2.0, "items.1.id": 4.0}},
		{method: "GET", target: "/orders/9", wantStatus: 404},
		{method: "GET", target: "/customers/2", wantStatus: 200, want: map[string]any{"id": 2.0, "name": "Bob Baker"}},
		{method: "GET", target: "/products/1", wantStatus: 200, want: map[string]any{"id": 1.0, "price_cents": 24900.0}},
		{method: "GET", target: "/products?category=books", wantStatus: 200, want: map[string]any{"total": 1.0, "items.0.id": 2.0}},
	})
}

// TestEditedStepsAnswerWhatTheyCompute checks that a create whose compute and refuse an
// author has written answers what they compute. That is the status, the line prices and the
// total that the spec states in prose. It is also the 422 that the spec declares for a
// customer or a product that does not exist, which writes nothing.
func TestEditedStepsAnswerWhatTheyCompute(t *testing.T) {
	t.Parallel()
	s := serveOrders(t, ordersEdits(t, true))
	sendExchanges(t, s, []exchange{
		{method: "POST", target: "/orders", body: `{"customer_id":1,"lines":[{"product_id":2,"quantity":3},{"product_id":1,"quantity":1}]}`, wantStatus: 201, wantHeaders: map[string]string{"Location": "/orders/4"},
			want: map[string]any{"id": 4.0, "status": "pending", "lines.0.unit_price_cents": 450.0, "lines.1.unit_price_cents": 24900.0, "total_cents": 26250.0}},
		{method: "GET", target: "/orders/4", wantStatus: 200, want: map[string]any{"status": "pending", "total_cents": 26250.0, "lines.0.unit_price_cents": 450.0}},
		{method: "POST", target: "/orders", body: `{"customer_id":9,"lines":[{"product_id":2,"quantity":1}]}`, wantStatus: 422},
		{method: "POST", target: "/orders", body: `{"customer_id":1,"lines":[{"product_id":9,"quantity":1}]}`, wantStatus: 422},
		// The body is checked before refuse runs. A body that breaks its schema gets its 400.
		{method: "POST", target: "/orders", body: `{"customer_id":1}`, wantStatus: 400},
		{method: "GET", target: "/orders", wantStatus: 200, want: map[string]any{"total": 4.0}},
		{method: "GET", target: "/orders/5", wantStatus: 404},
		// A status that Prefer asks for is still answered, without running either step's write.
		{method: "POST", target: "/orders", body: `{"customer_id":9,"lines":[{"product_id":2,"quantity":1}]}`, headers: map[string]string{"Prefer": "code=201"}, wantStatus: 201},
		{method: "GET", target: "/orders", wantStatus: 200, want: map[string]any{"total": 4.0}},
	})
}

// TestABodyBreakingItsSchemaReachesNoStep checks that a body that breaks the request schema
// is answered before either step runs, as the comment over the steps says. With steps that
// fail whenever they run, each such body still gets the spec's 400. Only a body that the
// schema accepts reaches the steps.
func TestABodyBreakingItsSchemaReachesNoStep(t *testing.T) {
	t.Parallel()
	edits := append(ordersEdits(t, false), edit{"routes/orders.jsonnet", func(s string) string {
		s = strings.ReplaceAll(s, "local compute(rec) = rec;\n", "local compute(rec) = error 'compute ran';\n")
		return strings.ReplaceAll(s, "local refuse(rec) = null;\n", "local refuse(rec) = error 'refuse ran';\n")
	}})
	s := serveOrders(t, edits)
	sendExchanges(t, s, []exchange{
		{method: "POST", target: "/orders", body: `{"customer_id":1}`, wantStatus: 400},
		{method: "POST", target: "/orders", body: `{"customer_id":"one","lines":[{"product_id":1,"quantity":1}]}`, wantStatus: 400},
		{method: "POST", target: "/orders", body: `{"customer_id":1,"lines":[{"product_id":1,"quantity":0}]}`, wantStatus: 400},
		{method: "POST", target: "/orders", body: `[]`, wantStatus: 400},
		{method: "PATCH", target: "/orders/1", body: `{"status":"lost"}`, wantStatus: 400},
		// The steps are live. A body that the schema accepts reaches them, and their error is a 500.
		{method: "POST", target: "/orders", body: `{"customer_id":1,"lines":[{"product_id":1,"quantity":1}]}`, wantStatus: 500},
		{method: "PATCH", target: "/orders/1", body: `{"status":"shipped"}`, wantStatus: 500},
	})
}

// TestTodoMarksAreWhatTheReportCounts checks that every mark that import writes is one line
// in one form, at the place the report names. The last line of the report counts the marks
// and says how to list them.
func TestTodoMarksAreWhatTheReportCounts(t *testing.T) {
	t.Parallel()
	for _, fixture := range statefulFixtures {
		for _, opts := range []Options{{}, {Stateless: true}} {
			t.Run(fmt.Sprintf("%s/stateless=%v", fixture, opts.Stateless), func(t *testing.T) {
				t.Parallel()
				holdMarksToTheReport(t, generateFixture(t, specFile(t, filepath.Join(fixtures, fixture)), opts))
			})
		}
	}
}

func holdMarksToTheReport(t *testing.T, res *Result) {
	t.Helper()
	{
		{
			marks := 0
			for path, b := range res.Files {
				for line := range strings.SplitSeq(string(b), "\n") {
					if !strings.Contains(line, "TODO(liar)") {
						continue
					}
					marks++
					if !strings.HasPrefix(strings.TrimSpace(line), "// TODO(liar): ") {
						t.Errorf("%s: %q is not a mark's own line", path, line)
					}
				}
			}
			if marks != len(res.Report.Todos) {
				t.Errorf("the files hold %d marks, the report %d: %v", marks, len(res.Report.Todos), res.Report.Todos)
			}
			for _, td := range res.Report.Todos {
				if !strings.Contains(string(res.Files[td.File]), "// TODO(liar): "+td.Text+"\n") {
					t.Errorf("%s has no mark %q", td.File, td.Text)
				}
			}
			lines := res.Report.Lines()
			want := fmt.Sprintf("%d TODO(liar) %s; to list %s, run grep -rn 'TODO(liar)' .", marks, plural(marks, "mark", "marks"), plural(marks, "it", "them"))
			if marks == 0 {
				want = ""
			}
			if got := lines[len(lines)-1]; marks > 0 && got != want || marks == 0 && strings.Contains(got, "TODO(liar)") {
				t.Errorf("the report ends %q, want %q", got, want)
			}
		}
	}
}

// TestEveryStatefulWriteHasItsSteps checks that every stateful write has the two named steps
// that an author's logic goes in. A remove has only refuse, because it stores nothing. Each
// step has a comment above it, or refuse is right under compute and one comment says what
// both are for.
func TestEveryStatefulWriteHasItsSteps(t *testing.T) {
	t.Parallel()
	for _, fixture := range statefulFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			spec := parseFixture(t, filepath.Join(fixture, filepath.Base(specFile(t, filepath.Join(fixtures, fixture)))))
			plan, _, err := analyze(spec, Options{})
			if err != nil {
				t.Fatal(err)
			}
			res, err := Generate(spec, Options{Source: "openapi.yaml"})
			if err != nil {
				t.Fatal(err)
			}
			for _, rf := range plan.routes {
				writes, removes := 0, 0
				for _, ops := range rf.ops {
					for _, o := range ops {
						if o.write != nil {
							writes++
							if o.write.kind == writeRemove {
								removes++
							}
						}
					}
				}
				path := "routes/" + rf.name + ".jsonnet"
				lines := strings.Split(string(res.Files[path]), "\n")
				steps := map[string]int{}
				for i, line := range lines {
					step := strings.TrimSpace(line)
					if step != "local compute(rec) = rec;" && step != "local refuse(rec) = null;" {
						continue
					}
					steps[step]++
					above := i - 1
					if above > 0 && step == "local refuse(rec) = null;" && strings.TrimSpace(lines[above]) == "local compute(rec) = rec;" {
						above--
					}
					if above < 0 || !strings.HasPrefix(strings.TrimSpace(lines[above]), "//") {
						t.Errorf("%s:%d: %s has no comment above it", path, i+1, step)
					}
				}
				if got := steps["local refuse(rec) = null;"]; got != writes {
					t.Errorf("%s: %d refuse steps, want one per stateful write, %d", path, got, writes)
				}
				if got := steps["local compute(rec) = rec;"]; got != writes-removes {
					t.Errorf("%s: %d compute steps, want one per stateful write that stores a record, %d", path, got, writes-removes)
				}
			}
		})
	}
}

// TestNothingUndoneMarksNoOperation checks a spec whose operations leave nothing undone
// (stateful-items). Each write in it keeps what it writes and chooses every status that it
// declares, and no query parameter goes unread. Such a spec gets no mark on any operation.
// It gets only the mark that every import with data has: the place where the records a test
// needs go. No model is marked, because data/ holds what a record's fields are.
func TestNothingUndoneMarksNoOperation(t *testing.T) {
	t.Parallel()
	res := generateFixture(t, specFile(t, filepath.Join(fixtures, "stateful-items")), Options{})
	if len(res.Report.Todos) == 0 {
		t.Fatal("no marks at all: want the places every import has")
	}
	for _, td := range res.Report.Todos {
		if td.Op != "" || !strings.HasPrefix(td.Text, "add the records a test needs to data/") {
			t.Errorf("a mark on what nothing leaves undone: %+v", td)
		}
	}
	for path, b := range res.Files {
		if (strings.HasPrefix(path, "routes/") || strings.HasPrefix(path, "model/")) && strings.Contains(string(b), "TODO(liar)") {
			t.Errorf("%s holds a mark", path)
		}
	}
}

// TestAStatelessWriteIsMarked checks that a write that the import leaves stateless is marked
// where its handler starts, saying what to write, and that a stateful write is not. The cases
// are the create and patch of orders, stateful and stateless, and writes in two other
// fixtures. A write that the spec keeps stateless
// itself, with x-liar-resource: false, is not marked.
func TestAStatelessWriteIsMarked(t *testing.T) {
	t.Parallel()
	mark := "// TODO(liar): " + statelessMark + "\n"
	cases := []struct {
		fixture string
		opts    Options
		file    string
		want    []string // the operations marked, in the report's order
	}{
		{"orders", Options{}, "routes/orders.jsonnet", nil},
		{"orders", Options{Stateless: true}, "routes/orders.jsonnet", []string{"POST /orders", "PATCH /orders/{orderId}"}},
		{"stateful-hatches", Options{}, "routes/logs.jsonnet", nil},
		{"stateful-paths", Options{}, "routes/me.jsonnet", []string{"PATCH /me"}},
		{"stateful-hatches", Options{}, "routes/hosts.jsonnet", nil},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s/%s/stateless=%v", c.fixture, c.file, c.opts.Stateless), func(t *testing.T) {
			t.Parallel()
			res := generateFixture(t, specFile(t, filepath.Join(fixtures, c.fixture)), c.opts)
			var got []string
			for _, td := range res.Report.Todos {
				if td.File == c.file && td.Text == statelessMark {
					got = append(got, td.Op)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("marked %v, want %v", got, c.want)
			}
			if n := strings.Count(string(res.Files[c.file]), mark); n != len(c.want) {
				t.Errorf("%s holds the mark %d times, want %d", c.file, n, len(c.want))
			}
		})
	}
}
