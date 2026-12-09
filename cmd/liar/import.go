package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ph-s/liar/internal/coverage"
	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
	"github.com/ph-s/liar/internal/openapi"
	"github.com/ph-s/liar/internal/scaffold"
)

const importLong = `liar import: write a mock from an OpenAPI 3.0, 3.1 or 3.2 spec.

<spec> is a YAML or JSON file, or the http or https URL of one:

  liar import https://api.example.com/openapi.yaml

A URL is fetched once, through the proxy HTTP_PROXY, HTTPS_PROXY and
NO_PROXY name, with no credentials: for a spec behind a login, download it
yourself and import the file. The spec is kept in the spec folder of
[dir], where 'liar test --coverage' reads it again. Its $refs must point
inside it: nothing else is fetched.

The mock is written into [dir], the current folder by default, which is
created if it does not exist:

  liar.jsonnet               adds the route files together
  routes/<resource>.jsonnet  what each operation answers, a file per tag
  data/<Model>.json          the records a list or a lookup answers
  model/<Model>.libsonnet    per schema: what a record looks like, new(fields)
  schema/<Model>.json        per schema: JSON Schema, for a request body
  lib/check.libsonnet        what data/ is checked against
  lib/errors.jsonnet         when the spec's errors share one shape
  lib/schemas.libsonnet      when a schema refers to another
  lib/bundles.json           the schema files each of those needs
  lib/authorize.libsonnet    when an operation requires a security scheme
  lib/webhooks.libsonnet     when the spec has webhooks
  tests/<resource>.seed.json     requests made from the spec's structure
  tests/<resource>.example.json  requests made from the spec's request examples

The import writes a test only when the mock it wrote answers it as the test
says. It names each request example the mock does not answer so.

--dry-run prints the files it would write and what it would report, and
writes nothing.

A GET that answers a list of a model answers the records in data/, filtered
by any query parameter named like a field, sorted by a sort parameter whose
values are its fields, and paged by the ones named like a page. A GET with a
path parameter named for a field (petId, or id, for a Pet) answers that
record, or a 404. data/ starts with the spec's examples; write the records a
test needs there. Any other operation answers with the spec's example, or
with a value of its model's shape where there is none. A request with
Prefer: code=<status> gets that declared status instead. A request body that breaks
its schema gets the spec's declared 4xx, and the violations go to std.trace,
which 'liar serve --verbose' shows. To answer with the violations as Problem
Details instead, add showViolations: true to an operation's table in its
route file, beside its responses; each route answers with liar/http.libsonnet.

A resource the spec shows in full, a collection path and an item path below
it with a list, a read and a write of one model, is stateful: what a client
creates, replaces, patches or deletes is kept in memory, from data/, and read
back in the spec's own shapes. liar import prints which resources it made
stateful and which operations it left stateless and why. Each write of such
a resource has compute and refuse in its route, for the logic the spec states
only in words; every place left to write is a // TODO(liar): comment saying
what, and the report counts them.
x-liar-resource and x-liar-key in the spec force or suppress a resource,
and x-liar-ref on a field names the record it refers to;
--stateless makes none.

From then on the files are yours to edit. An existing file is not
overwritten: if the mock or a test the import proposes would replace one, liar
import names each one and writes nothing.
With --overwrite it replaces them, and names each file in the folders it
writes into that it did not write this time, and leaves it. To import a new
version of the spec:

  1. Commit the mock.
  2. Run liar import again with --overwrite.
  3. Bring your edits back from the diff.

liar import ends by saying what 'liar check' would report about the mock it
wrote, and how much of the spec it covers, which 'liar test --coverage'
lists.

Exit codes: 0 written, 1 a failure on liar's side, refusing to overwrite a
file included, 2 usage, 3 a spec that cannot be fetched or read.`

func newImportCmd(e env) *cobra.Command {
	var stateless, overwrite, dryRun bool
	c := &cobra.Command{
		Use:   "import <spec> [dir]",
		Short: "write a mock into this folder, or into dir, from an OpenAPI 3.0, 3.1 or 3.2 spec",
		Long:  importLong,
		Args: func(c *cobra.Command, args []string) error {
			if len(args) == 0 || len(args) > 2 {
				return usagef(c, "takes one spec, a file or an http or https URL, and at most one folder, got %d arguments", len(args))
			}
			if scheme := otherScheme(args[0]); scheme != "" {
				return usagef(c, "reads a spec from a file or an http or https URL, not %s://", scheme)
			}
			if dryRun && overwrite {
				return usagef(c, "--dry-run writes nothing, so --overwrite has nothing to replace; pass only one of them")
			}
			return nil
		},
		RunE: func(c *cobra.Command, args []string) error {
			dir, err := targetDir(e, args[1:])
			if err != nil {
				return err
			}
			opts := openapi.Options{Stateless: stateless}
			if dryRun {
				return runDryImport(c, args[0], opts, dir)
			}
			return runImport(c, args[0], opts, dir, overwrite)
		},
	}
	c.Flags().BoolVar(&stateless, "stateless", false, "make no resource stateful: every operation answers as the spec describes, and nothing a client writes is kept")
	c.Flags().BoolVar(&overwrite, "overwrite", false, "replace the files this import writes where they exist, the copy of a fetched spec included; any other file is left as it is")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "print the files the import would write and what it would report, and write nothing")
	return c
}

// targetDir returns the folder that init and import write into. It is the folder in args if
// there is one, relative to the folder the command runs in, and otherwise that folder itself.
// targetDir does not create the folder, so a refused command or a dry run leaves no empty
// folder behind.
func targetDir(e env, args []string) (string, error) {
	wd, err := e.Dir()
	if err != nil {
		return "", err
	}
	if len(args) == 0 {
		return wd, nil
	}
	if filepath.IsAbs(args[0]) {
		return args[0], nil
	}
	return filepath.Join(wd, args[0]), nil
}

// runDryImport runs liar import --dry-run. It prints the paths that runImport would write to
// stdout, and the warnings and the report to stderr. It leaves out the load check and the seed
// tests, because both run the mock from the files on disk, and a dry run writes none. The
// alternative is to write into a temporary folder to run them, but that makes a preview as
// slow as the import itself.
func runDryImport(c *cobra.Command, path string, opts openapi.Options, dir string) error {
	stdout, stderr := c.OutOrStdout(), c.ErrOrStderr()
	res, files, err := generateFrom(path, opts, dir)
	if err != nil {
		return givenWrong(err)
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "liar import: %s\n", w)
	}
	// The paths are relative to dir, as an import names the files it writes.
	for _, p := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintln(stdout, filepath.FromSlash(p))
	}
	for _, l := range res.Report.Lines() {
		fmt.Fprintf(stderr, "liar import: %s\n", l)
	}
	if len(res.Tests) > 0 {
		fmt.Fprintln(stderr, "liar import: tests/ is not listed: an import writes only the tests the mock it wrote is seen to pass, and a dry run serves none")
	}
	return nil
}

// runImport writes the mock for one spec, a file or a URL, into dir. With overwrite, it
// replaces the files that a previous import wrote. It sets opts.Source and opts.From from path.
//
// A spec read from a URL is kept in dir, in spec/. Then liar test --coverage reads the same
// bytes offline on every run, and version control shows what a new version changed. The
// alternative is to record only the URL, but then the check needs the network, and it changes
// under the user whenever the spec is republished.
func runImport(c *cobra.Command, path string, opts openapi.Options, dir string, overwrite bool) error {
	stdout, stderr := c.OutOrStdout(), c.ErrOrStderr()
	res, files, err := generateFrom(path, opts, dir)
	if err != nil {
		return givenWrong(err)
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "liar import: %s\n", w)
	}
	write := scaffold.Write
	if overwrite {
		write = scaffold.Replace
	} else {
		err = refuseExisting(dir, files, res.Tests)
	}
	if err == nil {
		err = write(dir, files, stdout)
	}
	if err != nil {
		rerr := refused(stderr, "liar import", err)
		if _, ok := errors.AsType[*scaffold.ExistsError](err); ok {
			fmt.Fprintln(stderr, "liar import: to replace them with the files from this spec, run liar import again with --overwrite")
		}
		return rerr
	}
	// The report says what the mock keeps of what clients write. It is printed once the files
	// exist.
	for _, l := range res.Report.Lines() {
		fmt.Fprintf(stderr, "liar import: %s\n", l)
	}
	// This note is not part of the report, because a dry run prints the report too, and a dry
	// run writes nothing to commit. liar only says to commit. It does not commit itself,
	// because the folder may hold other uncommitted work, or may not be in git.
	fmt.Fprintln(stderr, "liar import: a commit now keeps your edits apart in a diff; if this folder is in git, commit these files before you edit them")
	// This is what liar check would say about the mock just written. On a clean import it says
	// nothing. Otherwise it reports what the spec's own examples left wrong in data/, before
	// anyone serves the mock.
	vm, err := loader.NewVM(eval.Options{RouterPath: filepath.Join(dir, "liar.jsonnet")})
	if err != nil {
		return err
	}
	table, err := loader.RouteTable(vm, defaultTimeout)
	if err != nil {
		return fmt.Errorf("the router it wrote does not load: %w", err)
	}
	if warnings := table.Warnings(); len(warnings) > 0 {
		fmt.Fprint(stderr, loader.FormatWarnings(warnings))
		fmt.Fprintf(stderr, "liar import: %s reports %d %s in what was written; see above\n", checkCmdLine, len(warnings), plural(len(warnings), "problem", "problems"))
	}
	if len(res.Warnings) > 0 {
		fmt.Fprintf(stderr, "liar import: %d %s left out; see above\n", len(res.Warnings), plural(len(res.Warnings), "thing", "things"))
	}
	// This is where the work starts: what of the spec the mock covers as written, which liar
	// test --coverage then counts down. The import prints only the summary. liar test lists the
	// open elements.
	r, seeds, err := writeProposedTests(stdout, stderr, dir, res, write)
	if err != nil {
		return err
	}
	if overwrite {
		written := slices.Collect(maps.Keys(files))
		left, err := leftAsTheyWere(dir, append(written, seeds...))
		if err != nil {
			return err
		}
		for _, p := range left {
			fmt.Fprintf(stderr, "liar import: %s was not written by this import and is left as it was\n", p)
		}
	}
	fmt.Fprintf(stderr, "liar import: %s; liar test --coverage lists what is open\n", r.Summary())
	return nil
}

// refuseExisting returns an *scaffold.ExistsError that names each file of the mock, and each
// test the import proposes, that already exists in dir. It returns nil if there is none. Which
// of the proposed tests the import would write is known only once the mock is on disk, since a
// test is kept only if the mock passes it. So a proposed test that exists refuses the import,
// kept or not, and nothing is written. The alternative is to run the proposals against a scratch
// copy of the mock first, which loads and runs a large spec's mock twice.
func refuseExisting(dir string, files map[string][]byte, tests map[string][]openapi.Test) error {
	paths := slices.Sorted(maps.Keys(files))
	paths = append(paths, slices.Collect(maps.Keys(tests))...)
	existing := scaffold.Existing(dir, paths)
	if len(existing) == 0 {
		return nil
	}
	slices.Sort(existing)
	return &scaffold.ExistsError{Paths: existing}
}

// generateFrom returns the mock for the spec at path, a file or a URL, and the files to write
// for it into dir. The files are the mock's, and a copy of a fetched spec, which the router's
// header names.
func generateFrom(path string, opts openapi.Options, dir string) (*openapi.Result, map[string][]byte, error) {
	data, err := readSpec(path)
	if err != nil {
		return nil, nil, err
	}
	spec, err := openapi.Parse(data)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	opts.Source = sourceFrom(path, dir)
	if isSpecURL(path) {
		// spec/ keeps the reference spec apart from the files the import writes from it, so a
		// repository that holds one mock shows the API it stands in for in a folder of its
		// own. The alternative, the mock's own folder, puts the spec among liar.jsonnet,
		// routes/ and data/, where nothing says which file is the source and which the mock.
		opts.Source = "spec/" + savedName(path, data)
		opts.From = redacted(path)
	}
	res, err := openapi.Generate(spec, opts)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	files := res.Files
	if opts.From != "" {
		files = maps.Clone(res.Files)
		files[opts.Source] = data
	}
	return res, files, nil
}

// sourceFrom returns how the router's header names the spec file at path, so that liar test
// --coverage can read it again from dir. It is the path relative to dir, so a mock written
// into another folder still finds the spec. The alternative is the base name of the file
// alone, which finds a spec only if it sits in the mock's own folder.
func sourceFrom(path, dir string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		if rel, err := filepath.Rel(dir, abs); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(path)
}

// writeProposedTests writes the tests that the import proposes and that the mock just written
// answers as they say. It writes only those. A proposal is drawn from the plan, and running it
// shows that it is right. The alternative is to write them all, but then a failing seed would
// be the agent's first failure to debug, in a file it did not write.
//
// The run that proposes the tests is also the count that the import ends with. A test that
// fails shows no element, so the tests written show what all of them did, and the folder need
// not be run again. The alternative is to run liar test over what was written, but that loads
// and runs the mock of a large spec twice.
//
// writeProposedTests returns the paths it wrote next to the count. It writes with write, which
// is scaffold.Write or, under --overwrite, scaffold.Replace.
func writeProposedTests(stdout, stderr io.Writer, dir string, res *openapi.Result, write func(string, map[string][]byte, io.Writer) error) (*coverage.Result, []string, error) {
	var proposed []coverage.Named
	for _, name := range slices.Sorted(maps.Keys(res.Tests)) {
		proposed = append(proposed, coverage.Named{Name: name, Tests: openapi.TestFile{Tests: res.Tests[name]}})
	}
	r, err := runTests(dir, proposed, res.Elements, res.Base)
	if err != nil {
		return nil, nil, err
	}
	reportRefusedExamples(stderr, r)
	r.Failed = nil
	passed := map[string]bool{}
	for _, run := range r.Runs {
		if run.Passed {
			passed[run.File+"\x00"+run.Name] = true
		}
	}
	files := map[string][]byte{}
	for _, f := range proposed {
		var kept []openapi.Test
		for _, c := range f.Tests.Tests {
			if passed[f.Name+"\x00"+c.Name] {
				kept = append(kept, c)
			}
		}
		if len(kept) == 0 {
			continue
		}
		b, err := json.MarshalIndent(openapi.TestFile{Tests: kept}, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		files[f.Name] = append(b, '\n')
	}
	if len(files) == 0 {
		return r, nil, nil
	}
	if err := write(dir, files, stdout); err != nil {
		return nil, nil, refused(stderr, "liar import", err)
	}
	return r, slices.Collect(maps.Keys(files)), nil
}

// reportRefusedExamples names on stderr each failed step of an example test in r. A seed test
// that fails is liar's guess, and liar drops it without a word. An example test that fails is
// the spec's own request, which the spec's own mock does not answer as the spec says. Either
// the spec contradicts itself, or a route needs logic. The author sees the failed step.
func reportRefusedExamples(stderr io.Writer, r *coverage.Result) {
	var prefixes []string
	for _, run := range r.Runs {
		if !run.Passed && strings.HasSuffix(run.File, openapi.ExampleSuffix) {
			prefixes = append(prefixes, fmt.Sprintf("test %q,", run.Name))
		}
	}
	for _, f := range r.Failed {
		if slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(f, p) }) {
			fmt.Fprintf(stderr, "liar import: not written, as the mock does not answer the spec's example as the spec says: %s\n", f)
		}
	}
}

// leftAsTheyWere returns each file that the import did not write this time, under a folder
// that it writes into (routes/, model/, data/ and the rest). The paths are slash-separated and
// sorted. Such a file is one that the previous version of the spec made and this one does not,
// or one of the user's own. liar deletes neither, because it cannot tell the two apart. The
// user can, with version control.
func leftAsTheyWere(dir string, written []string) ([]string, error) {
	wrote := map[string]bool{}
	folders := map[string]bool{}
	for _, p := range written {
		wrote[p] = true
		if top, _, ok := strings.Cut(p, "/"); ok {
			folders[top] = true
		}
	}
	var left []string
	for _, top := range slices.Sorted(maps.Keys(folders)) {
		err := filepath.WalkDir(filepath.Join(dir, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			if rel = filepath.ToSlash(rel); !wrote[rel] {
				left = append(left, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(left)
	return left, nil
}

// redacted returns raw with any password masked, for what is written into the mock. A URL with
// user:password@ in it would otherwise be committed with the router.
func redacted(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Redacted()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
