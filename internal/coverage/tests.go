package coverage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// testsFormat describes the shape of a tests/ file. It is part of the problem that a file of
// another shape gets.
const testsFormat = `a tests file is {"cast": "...", "tests": [{"name", "assumed", "steps": [{"method", "path", "headers", "body", "status"}]}]}`

// ReadTests returns the files in dir/tests, by name. It also returns the reason for each file
// that could not be read.
func ReadTests(dir string) ([]Named, []string) {
	paths, _ := filepath.Glob(filepath.Join(dir, "tests", "*.json"))
	slices.Sort(paths)
	var out []Named
	var problems []string
	for _, p := range paths {
		rel := "tests/" + filepath.Base(p)
		f, err := readCaseFile(p)
		if err != nil {
			problems = append(problems, rel+": "+err.Error())
			continue
		}
		for i, c := range f.Tests {
			if c.Name == "" || len(c.Steps) == 0 {
				problems = append(problems, fmt.Sprintf("%s: test %d needs a name and at least one step", rel, i+1))
			}
		}
		out = append(out, Named{rel, f})
	}
	return out, problems
}

func readCaseFile(path string) (File, error) {
	var f File
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return f, fmt.Errorf("%w; %s", err, testsFormat)
	}
	return f, nil
}

// run holds how the steps of one test were answered.
type run struct {
	name   string
	steps  []stepRun
	failed []string
}

func (r run) passed() bool { return len(r.failed) == 0 }

// stepRun is one step as it was sent and answered.
type stepRun struct {
	sent   *http.Request
	query  url.Values
	answer Answer
	// prefer is true if the step asked for its status with Prefer: code=. Such a step shows
	// that the status exists, but not that the mock reaches it.
	prefer bool
	body   []byte
}

// send runs c from a fresh store, step by step. It stops at the first step that is not
// answered with the status it asks for.
func send(mock Mock, c Test) run {
	r := run{name: c.Name}
	mock.Reset()
	for i, st := range c.Steps {
		who := fmt.Sprintf("test %q, step %d (%s %s)", c.Name, i+1, st.Method, st.Path)
		req, err := request(st)
		if err != nil {
			r.failed = append(r.failed, who+": "+err.Error())
			return r
		}
		ans := mock.Do(req)
		r.steps = append(r.steps, stepRun{
			sent: req, query: req.URL.Query(), answer: ans, body: st.Body,
			prefer: strings.Contains(strings.ToLower(req.Header.Get("Prefer")), "code="),
		})
		if ans.Status != st.Status {
			r.failed = append(r.failed, fmt.Sprintf("%s: answered %d, not %d: %s", who, ans.Status, st.Status, short(ans.Body)))
			return r
		}
	}
	return r
}

// request returns the request that st sends. It sends the body as JSON, unless the headers
// name another Content-Type and the body is a string. Then it sends the string as it is.
func request(st Step) (*http.Request, error) {
	if st.Method == "" || !strings.HasPrefix(st.Path, "/") {
		return nil, errors.New("a step needs a method and a path starting with /")
	}
	ctype := ""
	for k, v := range st.Headers {
		if strings.EqualFold(k, "Content-Type") {
			ctype = v
		}
	}
	var body io.Reader
	if len(st.Body) > 0 {
		var s string
		if ctype != "" && !isJSON(ctype) && json.Unmarshal(st.Body, &s) == nil {
			body = strings.NewReader(s)
		} else {
			body = bytes.NewReader(st.Body)
			ctype = cmpOr(ctype, "application/json")
		}
	}
	req := httptest.NewRequest(st.Method, st.Path, body)
	for k, v := range st.Headers {
		req.Header.Set(k, v)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	return req, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func isJSON(ctype string) bool {
	mt := mediaOf(ctype)
	return mt == "application/json" || strings.HasSuffix(mt, "+json")
}

// mediaOf returns a Content-Type's media type, without its parameters.
func mediaOf(ctype string) string {
	mt, _, err := mime.ParseMediaType(ctype)
	if err != nil {
		return strings.TrimSpace(strings.SplitN(ctype, ";", 2)[0])
	}
	return mt
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
