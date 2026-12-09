package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
	"github.com/ph-s/liar/internal/router"
)

const routesLong = `liar routes: print a mock's route table.

liar routes loads a liar file the way 'liar serve' does (by default the
first that exists of liar.jsonnet, liar.json, .liar/liar.jsonnet and
.liar/liar.json) and prints its route table on stdout, most specific
pattern first: the order a request's path is matched in. It serves nothing.

Before the table, on stderr, it prints every warning serve prints when it
loads the file. A warning does not change the exit code: 'liar check' is the
command that fails on one.

With --json it prints, in place of the table, the answer the MCP tool routes
gives: the routes, the warnings, whether there are none, and any load error
verbatim.

Exit codes: 0 the router loads, 1 a failure on liar's side, 2 usage, 3 the
router is missing or does not load, 4 loading ran past --timeout.`

const checkLong = `liar check: say whether a mock is right, for CI and agents.

liar check loads a liar file the way 'liar serve' does (by default the
first that exists of liar.jsonnet, liar.json, .liar/liar.jsonnet and
.liar/liar.json) and exits 3 if anything is wrong with it: the router does
not load, a route probably means something other than what was written, or the
router's checks:: field reports a problem, such as a record in data/ that
breaks its schema. Each is printed on stderr; stdout stays empty. The sample
calls of onError:: are run as part of the load.

It says nothing about an OpenAPI spec: 'liar test --coverage' does that.

With --json it prints the answer the MCP tool routes gives on stdout, the
route table included, and nothing on stderr.

Exit codes: 0 nothing is wrong, 1 a failure on liar's side, 2 usage, 3 the
router is missing or does not load, or something was reported, 4 loading ran
past --timeout.`

func newRoutesCmd(e env) *cobra.Command {
	return newLoadCmd(e, "routes [file]", "print the route table and what the router warns about", routesLong, false)
}

func newCheckCmd(e env) *cobra.Command {
	return newLoadCmd(e, "check [file]", "exit 3 if the mock does not load or anything about it is reported", checkLong, true)
}

// newLoadCmd builds the routes or the check command. Both load the router as
// serve does and report what the load found. strict is true for check, which
// prints no table and fails on a warning.
func newLoadCmd(e env, use, short, long string, strict bool) *cobra.Command {
	ef, evalSet := evalFlagSet("stop loading the router after this long and exit 4, as a duration `d` such as 5s; 0 for no timeout")
	var asJSON bool
	c := &cobra.Command{
		Use:         use,
		Short:       short,
		Long:        long,
		Args:        oneFile,
		Annotations: map[string]string{routerAnnotation: routerVariable},
		RunE: func(c *cobra.Command, args []string) error {
			return runLoad(c, ef, e.fileArg(args), strict, asJSON)
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "print the answer the MCP tool routes gives, as JSON, on stdout")
	c.Flags().AddFlagSet(evalSet)
	return c
}

func runLoad(c *cobra.Command, ef *evalFlags, file string, strict, asJSON bool) error {
	stdout, stderr := c.OutOrStdout(), c.ErrOrStderr()
	evalOpts := ef.evalOptions()
	evalOpts.RouterPath = file

	vm, err := loader.NewVM(evalOpts)
	var table *router.Table
	if err == nil {
		table, err = loader.RouteTable(vm, ef.timeout)
	}
	if _, ok := errors.AsType[*eval.InternalError](err); ok {
		return fmt.Errorf("internal error, a bug in liar: %w", err) // liar-side: exit 1
	}
	answer := routesAnswer(table, err)

	if asJSON {
		b, jerr := json.MarshalIndent(answer.cli(), "", "  ")
		if jerr != nil {
			return jerr
		}
		if _, jerr := fmt.Fprintf(stdout, "%s\n", b); jerr != nil {
			return jerr
		}
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return &exitCodeError{code: 4}
		case err != nil, strict && !answer.Valid:
			return &exitCodeError{code: 3}
		}
		return nil
	}

	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeError(stderr, &commandError{cmd: c.CommandPath(), err: err})
			return &exitCodeError{code: 4}
		}
		return givenWrong(err)
	}
	// The warnings go to stderr, before the rows. The table on stdout stays
	// parseable, and the reader sees a warning about it first.
	fmt.Fprint(stderr, loader.FormatWarnings(answer.Warnings))
	if strict {
		if !answer.Valid {
			return &exitCodeError{code: 3}
		}
		return nil
	}

	if len(answer.Routes) == 0 {
		// This goes to stderr. A router with no routes deserves a message more
		// than a blank screen does, and stdout stays parseable.
		fmt.Fprintln(stderr, "liar: the router declares no routes")
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for _, r := range answer.Routes {
		fmt.Fprintf(w, "%s\t%s\n", r.Method, r.Pattern)
	}
	return w.Flush()
}
