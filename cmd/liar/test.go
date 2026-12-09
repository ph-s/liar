package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ph-s/liar/internal/coverage"
	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/openapi"
	"github.com/ph-s/liar/internal/server"
)

const testLong = `liar test: run a mock's tests, and say what of its spec they do not show.

liar test loads a liar file the way 'liar serve' does (by default the
first that exists of liar.jsonnet, liar.json, .liar/liar.jsonnet and
.liar/liar.json) and runs every test in the tests/ folder beside it. A
test is a request, or several, and the status each must get:

  {"cast": "who and what exists in the API's world",
   "tests": [{"name": "...", "assumed": "what the spec does not say",
              "steps": [{"method": "POST", "path": "/pets",
                         "headers": {}, "body": {}, "status": 201}]}]}

Each test runs against the mock as liar serve answers it, from a store
reset to data/. A step that runs past --timeout gets the 504 liar serve
answers, and its test fails.

With --coverage, it also lists every element of the OpenAPI spec the mock
was imported from: each operation, each response by status and media type,
each request body, parameter, security requirement, enum value,
alternative, relation between models, list's paging, sort and filter,
callback, webhook and link. An element is covered when a test that passes
shows it, or, for an enum value, an alternative or a relation, a record in
the data/ folder beside the router does. A response counts with the status
it declares, without Prefer: code=, and a body its schema accepts. The spec
is the one the router names, the copy liar import kept, and a mock imported
--stateless is read as one. --spec names another spec, a YAML or JSON file
or the http or https URL of one, to see what a new version added; it reads
the spec published there now and writes nothing. A liar.json names no
spec, so give --spec.

liar test prints each step that failed and each file of tests/ or data/
that does not read. With --coverage it then prints each element still open,
what shows it and the file to write it in, and each element liar cannot
serve. Last come the count of tests, and with --coverage the count of
elements. The MCP tool test answers the same.

Exit codes: 0 every test passed and, with --coverage, nothing is open, 1 a
failure on liar's side, 2 usage, 3 a test failed, tests/ holds no test, a
file of tests/ does not read, the router is missing or does not load, or,
with --coverage, an element is open or the spec does not read or is not
named, 4 loading ran past --timeout.`

func newTestCmd(e env) *cobra.Command {
	ef, evalSet := evalFlagSet("stop loading the router after this long and exit 4, and answer a step that runs this long 504, as a duration `d` such as 5s; 0 for no timeout")
	var cov bool
	var spec string
	c := &cobra.Command{
		Use:         "test [file]",
		Short:       "run the mock's tests/, and with --coverage list what of its OpenAPI spec they do not show",
		Long:        testLong,
		Args:        oneFile,
		Annotations: map[string]string{routerAnnotation: routerVariable},
		PreRunE: func(c *cobra.Command, _ []string) error {
			if spec == "" {
				return nil
			}
			if !cov {
				return usagef(c, "--spec names the spec --coverage reads; give --coverage too")
			}
			if scheme := otherScheme(spec); scheme != "" {
				return usagef(c, "--spec reads a spec from a file or an http or https URL, not %s://", scheme)
			}
			return nil
		},
		RunE: func(c *cobra.Command, args []string) error {
			wd, err := e.Dir()
			if err != nil {
				return err
			}
			opts := ef.evalOptions()
			opts.RouterPath = e.fileArg(args)
			return runTest(c, opts, ef.timeout, cov, spec, wd)
		},
	}
	c.Flags().BoolVar(&cov, "coverage", false, "also list each element of the OpenAPI spec no test or record shows, and exit 3 while one is open")
	c.Flags().StringVar(&spec, "spec", "", "with --coverage, read this spec, a `file` or an http or https URL, in place of the one the router names")
	c.Flags().AddFlagSet(evalSet)
	return c
}

// testMock serves a router in process, as liar serve serves it, for the tests that liar test
// runs. It implements coverage.Mock with a server of its own and that server's tap. The server
// is its own so that the test tool leaves the store of the mock that liar mcp serves as it was.
type testMock struct {
	srv *server.Server
	tap *server.Tap
}

// tapSize is large enough to hold every request that a run of the tests makes, so the tap
// evicts none before it is read. A step reads its answer at once, and a send is read after
// the last step.
const tapSize = 1 << 16

// newTestMock serves the router that opts names, with the variables and clock in opts. Each
// step is limited by timeout, as liar serve limits a request. Close ends what the routes are
// still sending. If the load ran past timeout, newTestMock returns that error unchanged, so
// the caller can tell it apart.
func newTestMock(opts eval.Options, timeout time.Duration) (*testMock, error) {
	tap := server.NewTap(tapSize)
	srv := server.New(server.Options{
		Eval:    opts,
		Log:     server.LogQuiet,
		ErrOut:  io.Discard,
		Tap:     tap,
		Timeout: timeout,
	})
	if err := srv.LoadError(); err != nil {
		srv.EndWaits()
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fmt.Errorf("the router does not load, so no test was sent: %w", err)
	}
	return &testMock{srv: srv, tap: tap}, nil
}

func (m *testMock) Close() { m.srv.EndWaits() }

func (m *testMock) Reset() {
	m.srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/_liar/store", nil))
}

func (m *testMock) Do(req *http.Request) coverage.Answer {
	_, before, _ := m.tap.Since(0)
	m.srv.ServeHTTP(httptest.NewRecorder(), req)
	entries, _, _ := m.tap.Since(before)
	var ans coverage.Answer
	for _, e := range entries {
		if e.Sent != nil {
			continue
		}
		ans = coverage.Answer{ID: e.Seq, Status: e.Status, Header: e.Headers, Body: e.Body, Cut: e.BodyTruncated}
		if e.Matched != nil {
			ans.Method, ans.Pattern = e.Matched.Method, e.Matched.Pattern
		}
	}
	return ans
}

func (m *testMock) Sends() []coverage.Sent {
	m.srv.WaitSends()
	entries, _, _ := m.tap.Since(0)
	var out []coverage.Sent
	for _, e := range entries {
		if e.Sent != nil {
			out = append(out, coverage.Sent{After: e.Sent.After, Method: e.Method})
		}
	}
	return out
}

// runTests runs coverage.Run with files against the mock in dir, as liar import wrote it.
func runTests(dir string, files []coverage.Named, elements []openapi.Element, base string) (*coverage.Result, error) {
	m, err := newTestMock(eval.Options{RouterPath: filepath.Join(dir, "liar.jsonnet")}, defaultTimeout)
	if err != nil {
		return nil, err
	}
	defer m.Close()
	return coverage.Run(dir, files, elements, base, m), nil
}

// sourceLine matches the line in the router header that names the spec that liar import read.
var sourceLine = regexp.MustCompile(`liar import wrote these files from (.+?), once`)

// checkSpec returns the spec that liar test --coverage reads, and whether the router was
// imported with --stateless. The spec is spec if it is not empty, and otherwise the one that
// the router names. A relative spec is relative to wd, the folder the command runs in. The
// spec that the router names is relative to the router's folder, where liar import wrote it.
//
// A liar.json has no comment, so it names no spec and is never read as stateless. The
// alternative of looking for a liar.jsonnet beside it is rejected, because that is a
// different mock.
func checkSpec(spec, router, wd string) (string, bool, error) {
	if strings.HasSuffix(router, ".json") {
		if spec == "" {
			return "", false, fmt.Errorf("%s holds no comment, so it names no spec; give the spec: liar test --coverage --spec <spec>", filepath.Base(router))
		}
		return specPath(spec, wd), false, nil
	}
	text, err := os.ReadFile(router)
	if err != nil {
		return "", false, err
	}
	stateless := strings.Contains(string(text), "// "+openapi.StatelessHeader)
	if spec != "" {
		return specPath(spec, wd), stateless, nil
	}
	m := sourceLine.FindSubmatch(text)
	if m == nil {
		return "", false, fmt.Errorf("%s names no spec it was imported from; give the spec: liar test --coverage --spec <spec>", filepath.Base(router))
	}
	return filepath.Join(filepath.Dir(router), string(m[1])), stateless, nil
}

// specPath returns the location that spec is read from. A URL or an absolute path stays as it
// is, and a relative path is joined to wd.
func specPath(spec, wd string) string {
	if isSpecURL(spec) || filepath.IsAbs(spec) {
		return spec
	}
	return filepath.Join(wd, spec)
}

// elementsOf reads the spec at path, a file or a URL, and returns its elements.
func elementsOf(path string, opts openapi.Options) (*openapi.Result, error) {
	data, err := readSpec(path)
	if err != nil {
		return nil, err
	}
	spec, err := openapi.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	opts.Source = filepath.Base(path)
	res, err := openapi.Generate(spec, opts)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return res, nil
}

// testResult runs the tests beside the router that m serves. If cov is true, it also matches
// what they showed to the elements of spec, or of the spec that the router names. Both liar
// test and the MCP test tool use it. Every error it returns is about its input: a spec that
// does not read, or that the router does not name.
func testResult(m *testMock, router string, cov bool, spec, wd string) (*coverage.Result, error) {
	var elements []openapi.Element
	base := ""
	if cov {
		path, stateless, err := checkSpec(spec, router, wd)
		if err != nil {
			return nil, err
		}
		res, err := elementsOf(path, openapi.Options{Stateless: stateless})
		if err != nil {
			return nil, err
		}
		elements, base = res.Elements, res.Base
	}
	r := coverage.Check(filepath.Dir(router), elements, base, m)
	r.Coverage = cov
	return r, nil
}

// runTest runs liar test. It runs the tests beside the router that opts names, and if cov is
// true, it reports what of the spec they show. It loads the router before it reads the spec.
// The router is what the command names, and a router that does not load is the first thing to
// fix.
func runTest(c *cobra.Command, opts eval.Options, timeout time.Duration, cov bool, spec, wd string) error {
	m, err := newTestMock(opts, timeout)
	if err != nil {
		if _, ok := errors.AsType[*eval.InternalError](err); ok {
			return fmt.Errorf("internal error, a bug in liar: %w", err) // liar-side: exit 1
		}
		if errors.Is(err, context.DeadlineExceeded) {
			writeError(c.ErrOrStderr(), &commandError{cmd: c.CommandPath(), err: err})
			return &exitCodeError{code: 4}
		}
		return givenWrong(err)
	}
	defer m.Close()
	r, err := testResult(m, opts.RouterPath, cov, spec, wd)
	if err != nil {
		return givenWrong(err)
	}
	for _, l := range r.Lines() {
		fmt.Fprintln(c.OutOrStdout(), l)
	}
	if !r.Done() {
		return &exitCodeError{code: 3}
	}
	return nil
}
