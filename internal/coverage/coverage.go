// Package coverage runs the tests in a mock's tests/ folder against the mock. When asked, it
// also reports which elements of the mock's spec the tests show. This is what `liar test`
// prints, with or without --coverage.
//
// The package sends each test to the mock in process, the way `liar serve` answers it. The
// caller supplies the mock as a Mock. Routing, the store, Prefer, onError and send all apply.
// The package matches the answers to the elements that openapi.Generate lists. It matches the
// records in data/ to the elements that a record shows. It writes nothing.
//
// The package keeps its name although the command is now `liar test`. Running a test is what
// any test runner does, and the coverage is what this package adds.
package coverage

import (
	"fmt"
	"slices"

	"github.com/ph-s/liar/internal/openapi"
)

// File, Test and Step are aliases for the types that describe a tests/ file. See
// openapi.TestFile.
type (
	File = openapi.TestFile
	Test = openapi.Test
	Step = openapi.Step
)

// Named is a tests/ file and the tests it holds. Name is the file's path below the mock.
type Named struct {
	Name  string
	Tests File
}

// Result holds what the tests and the records showed.
type Result struct {
	// Coverage is true if the caller wants the spec's elements reported. If it is false, Lines
	// does not print the elements, and an open element does not stop Done from being true.
	Coverage bool
	// Elements lists every element of the spec, in the order the spec declares them. Each one
	// carries what showed it.
	Elements []Outcome
	// Failed lists the steps that were not answered with the status they ask for. Each entry
	// names its test.
	Failed []string
	// Problems lists the files in tests/ and data/ that could not be read.
	Problems []string
	// Assumed lists the names of the passing tests that set assumed.
	Assumed []string
	Runs    []TestRun
}

// TestRun records whether one test passed.
type TestRun struct {
	File, Name string
	Passed     bool
}

// Outcome is one element of the spec and what showed it.
type Outcome struct {
	openapi.Element
	// By is the name of the test that showed the element, or the data/ file that did. It is
	// empty if nothing showed it.
	By string
}

// Covered reports whether something showed the element.
func (o Outcome) Covered() bool { return o.By != "" }

// Check runs every test in dir/tests against mock, which serves the router in dir. It matches
// the answers, and the records in dir/data, to elements, the elements of the spec. base is the
// path under which the spec's routes are served.
func Check(dir string, elements []openapi.Element, base string, mock Mock) *Result {
	files, problems := ReadTests(dir)
	res := Run(dir, files, elements, base, mock)
	res.Problems = append(problems, res.Problems...)
	return res
}

// Run does what Check does, but for the tests in files instead of the tests in dir/tests.
func Run(dir string, files []Named, elements []openapi.Element, base string, mock Mock) *Result {
	res := &Result{}
	var runs []run
	for _, f := range files {
		for _, c := range f.Tests.Tests {
			r := send(mock, c)
			runs = append(runs, r)
			res.Runs = append(res.Runs, TestRun{File: f.Name, Name: c.Name, Passed: r.passed()})
			res.Failed = append(res.Failed, r.failed...)
			if r.passed() && c.Assumed != "" {
				res.Assumed = append(res.Assumed, c.Name)
			}
		}
	}
	seen := newEvidence(dir, elements, base, runs, mock.Sends())
	res.Problems = append(res.Problems, seen.problems...)
	for _, el := range elements {
		o := Outcome{Element: el}
		if el.Unserved == "" {
			o.By = seen.shownBy(el)
		}
		res.Elements = append(res.Elements, o)
	}
	return res
}

// Counts returns the result as numbers: the elements that something showed, the open elements,
// and the elements that liar cannot serve. The unserved elements are outside the total.
func (r *Result) Counts() (covered, open, unserved int) {
	for _, o := range r.Elements {
		switch {
		case o.Unserved != "":
			unserved++
		case o.Covered():
			covered++
		default:
			open++
		}
	}
	return covered, open, unserved
}

// Tests returns how many tests passed and how many ran.
func (r *Result) Tests() (passed, total int) {
	for _, run := range r.Runs {
		if run.Passed {
			passed++
		}
	}
	return passed, len(r.Runs)
}

// Done reports whether nothing is left to do. At least one test ran, no test failed, and every
// file was read. If Coverage is true, every servable element was also shown. A run of no tests
// is not done. This keeps an agent that loops until liar test exits 0 from stopping on a
// folder with nothing in it.
func (r *Result) Done() bool {
	passed, total := r.Tests()
	if total == 0 || passed < total || len(r.Failed) > 0 || len(r.Problems) > 0 {
		return false
	}
	_, open, _ := r.Counts()
	return !r.Coverage || open == 0
}

// Lines returns what liar test prints. It starts with each failed step and each file that
// could not be read. If Coverage is true, each open element follows, with what shows it and
// where to write it, and then each unserved element. The tests' count comes next. If Coverage
// is true, the elements' count comes last. Failures come first because they are what a reader
// of a test runner looks for.
func (r *Result) Lines() []string {
	out := slices.Concat(r.Failed, r.Problems)
	if r.Coverage {
		out = slices.Concat(out, r.OpenLines(), r.UnservedLines())
	}
	out = append(out, r.TestsSummary())
	if r.Coverage {
		out = append(out, r.Summary())
	}
	return out
}

// OpenLines returns one line for each open element. The line says what would show the element
// and which file to write it in.
func (r *Result) OpenLines() []string {
	out := []string{}
	for _, o := range r.Elements {
		if o.Unserved == "" && !o.Covered() {
			where := o.File
			if o.Line > 0 {
				where += fmt.Sprintf(" (spec line %d)", o.Line)
			}
			out = append(out, fmt.Sprintf("open %s: %s; %s", o.ID(), o.Need, where))
		}
	}
	return out
}

// UnservedLines returns one line for each element that liar cannot serve, with the reason.
func (r *Result) UnservedLines() []string {
	out := []string{}
	for _, o := range r.Elements {
		if o.Unserved != "" {
			out = append(out, fmt.Sprintf("unserved %s: %s", o.ID(), o.Unserved))
		}
	}
	return out
}

// TestsSummary returns the tests' count: how many passed out of how many ran. It also says how
// many of the passing tests assumed something that the spec does not say.
func (r *Result) TestsSummary() string {
	passed, total := r.Tests()
	if total == 0 {
		return "tests: 0 of 0 passed; tests/ beside the router holds no test; write one in tests/<name>.test.json"
	}
	s := fmt.Sprintf("tests: %d of %d passed", passed, total)
	if len(r.Assumed) > 0 {
		s += fmt.Sprintf("; %d assumed what the spec does not say", len(r.Assumed))
	}
	return s
}

// Summary returns the elements' count. It is the last line that liar test --coverage prints,
// and the line that liar import ends with. The tests' count says how many tests failed or
// assumed something, so this line does not.
func (r *Result) Summary() string {
	covered, open, unserved := r.Counts()
	s := fmt.Sprintf("coverage: %d of %d spec elements shown by a test or a record", covered, covered+open)
	if unserved > 0 {
		s += fmt.Sprintf("; %d unserved", unserved)
	}
	return s
}
