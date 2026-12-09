package coverage

import (
	"net/url"
	"slices"
	"testing"

	"github.com/ph-s/liar/internal/openapi"
)

func TestStatusMatches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		code     string
		status   int
		siblings []string
		want     bool
	}{
		{"201", 201, []string{"201"}, true},
		{"201", 200, []string{"201"}, false},
		{"2XX", 204, []string{"2XX", "200"}, true},
		{"2XX", 200, []string{"2XX", "200"}, false},
		{"default", 503, []string{"200", "default"}, true},
		{"default", 200, []string{"200", "default"}, false},
		{"default", 404, []string{"4XX", "default"}, false},
	}
	for _, tt := range tests {
		el := openapi.Element{Kind: openapi.KindResponse, Name: tt.code + " application/json"}
		if got := statusMatches(el, tt.status, tt.siblings); got != tt.want {
			t.Errorf("statusMatches(%s, %d, %q) = %v, want %v", tt.code, tt.status, tt.siblings, got, tt.want)
		}
	}
}

func TestSameShape(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"/pets/{petId}", "/pets/{id}", true},
		{"/v1/pets/{petId}", "/pets/{id}", true},
		{"/pets/findByStatus", "/pets/{id}", false},
		{"/pets", "/pets/{id}", false},
		{"/owners/{o}/pets", "/owners/{ownerId}/pets", true},
	}
	for _, tt := range tests {
		if got := sameShape(tt.pattern, tt.path); got != tt.want {
			t.Errorf("sameShape(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

func TestListShows(t *testing.T) {
	t.Parallel()
	list := func(name, size string, wrap ...string) openapi.Element {
		return openapi.Element{Kind: openapi.KindList, Name: name, Size: size, Wrap: wrap}
	}
	tests := []struct {
		name  string
		el    openapi.Element
		query string
		body  string
		want  bool
	}{
		{"a filter every record holds", list("filter kind", ""), "kind=van", `[{"kind":"van"},{"kind":"van"}]`, true},
		{"a filter a record breaks", list("filter kind", ""), "kind=van", `[{"kind":"van"},{"kind":"car"}]`, false},
		{"a filter that answers nothing", list("filter kind", ""), "kind=van", `[]`, false},
		{"a filter on a wrapped list", list("filter done", "", "data"), "done=true", `{"data":[{"done":true}]}`, true},
		{"a sort in its order", list("sort sort", ""), "sort=-title", `[{"title":"b"},{"title":"a"}]`, true},
		{"a sort out of its order", list("sort sort", ""), "sort=title", `[{"title":"b"},{"title":"a"}]`, false},
		{"a sort of one record", list("sort sort", ""), "sort=title", `[{"title":"a"}]`, false},
		{"a page within its size", list("page", "limit"), "limit=2", `[{"id":1},{"id":2}]`, true},
		{"a page past its size", list("page", "limit"), "limit=1", `[{"id":1},{"id":2}]`, false},
		{"an empty page", list("page", "limit"), "offset=10", `[]`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			q, _ := url.ParseQuery(tt.query)
			st := stepRun{query: q, answer: Answer{Body: tt.body}}
			if got := listShows(tt.el, st); got != tt.want {
				t.Errorf("listShows = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestResultLines checks Lines, Done and both summaries against what liar test prints, with
// and without coverage. Failures come first. The open and unserved elements appear only with
// coverage. The tests' count follows, and then, with coverage, the elements' count. A run is
// done only once a test ran.
func TestResultLines(t *testing.T) {
	t.Parallel()
	opEl := func(op string) openapi.Element {
		return openapi.Element{Kind: openapi.KindOperation, Op: op, File: "routes/pets.jsonnet", Need: "a test that sends it"}
	}
	shown := Outcome{Element: opEl("GET /pets"), By: "list"}
	open := Outcome{Element: opEl("POST /pets")}
	unserved := Outcome{Element: openapi.Element{Kind: openapi.KindOperation, Op: "TRACE /pets", Unserved: "liar serves no TRACE"}}
	passing := []TestRun{{File: "tests/a.test.json", Name: "list", Passed: true}}
	failing := append(slices.Clone(passing), TestRun{File: "tests/a.test.json", Name: "create"})
	const step = `test "create", step 1 (POST /pets): answered 400, not 201: {}`
	tests := []struct {
		name     string
		r        Result
		want     []string
		wantDone bool
	}{
		{
			name:     "every test passes, an element open, no coverage asked",
			r:        Result{Elements: []Outcome{shown, open}, Runs: passing},
			want:     []string{"tests: 1 of 1 passed"},
			wantDone: true,
		},
		{
			name: "every test passes, an element open, with coverage",
			r:    Result{Coverage: true, Elements: []Outcome{shown, open, unserved}, Runs: passing},
			want: []string{
				"open operation POST /pets: a test that sends it; routes/pets.jsonnet",
				"unserved operation TRACE /pets: liar serves no TRACE",
				"tests: 1 of 1 passed",
				"coverage: 1 of 2 spec elements shown by a test or a record; 1 unserved",
			},
		},
		{
			name:     "every element shown, with coverage, and an assumed test",
			r:        Result{Coverage: true, Elements: []Outcome{shown}, Runs: passing, Assumed: []string{"list"}},
			want:     []string{"tests: 1 of 1 passed; 1 assumed what the spec does not say", "coverage: 1 of 1 spec elements shown by a test or a record"},
			wantDone: true,
		},
		{
			name: "a test fails and a file does not read: they come first",
			r:    Result{Coverage: true, Elements: []Outcome{shown, open}, Runs: failing, Failed: []string{step}, Problems: []string{"tests/b.json: bad"}},
			want: []string{
				step,
				"tests/b.json: bad",
				"open operation POST /pets: a test that sends it; routes/pets.jsonnet",
				"tests: 1 of 2 passed",
				"coverage: 1 of 2 spec elements shown by a test or a record",
			},
		},
		{
			name: "a file that does not read fails the run without coverage",
			r:    Result{Runs: passing, Problems: []string{"tests/b.json: bad"}},
			want: []string{"tests/b.json: bad", "tests: 1 of 1 passed"},
		},
		{
			name: "no test ran",
			r:    Result{},
			want: []string{"tests: 0 of 0 passed; tests/ beside the router holds no test; write one in tests/<name>.test.json"},
		},
		{
			name: "no test ran, with coverage and nothing open",
			r:    Result{Coverage: true, Elements: []Outcome{unserved}},
			want: []string{
				"unserved operation TRACE /pets: liar serves no TRACE",
				"tests: 0 of 0 passed; tests/ beside the router holds no test; write one in tests/<name>.test.json",
				"coverage: 0 of 0 spec elements shown by a test or a record; 1 unserved",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.r.Lines(); !slices.Equal(got, tt.want) {
				t.Errorf("Lines() =\n%q\nwant\n%q", got, tt.want)
			}
			if got := tt.r.Done(); got != tt.wantDone {
				t.Errorf("Done() = %v, want %v", got, tt.wantDone)
			}
			// With coverage, the two summaries are the last two lines.
			if tt.r.Coverage {
				n := len(tt.want)
				if got := []string{tt.r.TestsSummary(), tt.r.Summary()}; !slices.Equal(got, tt.want[n-2:]) {
					t.Errorf("TestsSummary(), Summary() = %q, want %q", got, tt.want[n-2:])
				}
			} else if got := tt.r.TestsSummary(); got != tt.want[len(tt.want)-1] {
				t.Errorf("TestsSummary() = %q, want %q", got, tt.want[len(tt.want)-1])
			}
		})
	}
}
