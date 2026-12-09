package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/store"
)

const evalLong = `liar eval: evaluate a file and print the JSON.

liar eval evaluates one Jsonnet file the way 'liar serve' would, without the
HTTP: it prints what the file evaluates to, as JSON (by default the first that
exists of liar.jsonnet, liar.json, .liar/liar.jsonnet and
.liar/liar.json). It is not a router: no method,
no path, no envelope.

The written data exists only while a mock serves, so a route that reads it
needs --store to be called from a file: the data, as collection → key →
record, the shape a router's store:: field and GET /_liar/store have.

Exit codes: 0 ok, 1 a failure on liar's side, 2 usage, 3 the file or the
--store file is missing, raised an error, or (the --store file) is not data
of that shape, 4 the evaluation ran past --timeout.`

func newEvalCmd(e env) *cobra.Command {
	ef, evalSet := evalFlagSet("stop the evaluation after this long and exit 4, as a duration `d` such as 5s; 0 for no timeout")
	var storeFile string
	evalSet.StringVar(&storeFile, "store", "",
		"what liar/store.libsonnet answers, from `file`, which is evaluated as Jsonnet (JSON is Jsonnet) to collection → key → record; without it, reading the data is an error")
	setGroup(evalSet, groupEval)
	c := &cobra.Command{
		Use:         "eval [file]",
		Short:       "evaluate a Jsonnet file and print the JSON",
		Long:        evalLong,
		Args:        oneFile,
		Annotations: map[string]string{routerAnnotation: routerVariable},
		RunE: func(c *cobra.Command, args []string) error {
			return runEval(c, ef, e.fileArg(args), storeFile)
		},
	}
	c.Flags().AddFlagSet(evalSet)
	return c
}

func runEval(c *cobra.Command, ef *evalFlags, file, storeFile string) error {
	ctx, cancel := eval.WithTimeout(c.Context(), ef.timeout)
	defer cancel()

	// The store file is evaluated first and in full. An error in it is then
	// reported as the --store file's, never as the error of a route that happens
	// to read it.
	var data eval.StoreReader
	if storeFile != "" {
		raw, err := evalFile(ctx, c, ef, storeFile, "--store file", nil)
		if err != nil {
			return err
		}
		s := store.New()
		s.Seed(raw, nil)
		if err := s.Current().Err(); err != nil {
			fmt.Fprintf(c.ErrOrStderr(), "%s: --store %s: %v\n", c.CommandPath(), storeFile, err)
			return &exitCodeError{code: 3}
		}
		data = s.Current()
	}

	out, err := evalFile(ctx, c, ef, file, "file to evaluate", data)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := json.Indent(&buf, bytes.TrimSpace(out), "", "  "); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err = c.OutOrStdout().Write(buf.Bytes())
	return err
}

// evalFile evaluates file against data and returns its JSON. The role names the
// file in an error that liar raises. On failure it returns the error that sets
// the exit code. For a timeout or a Jsonnet error it has already written the
// message to stderr. report prints any other error.
func evalFile(ctx context.Context, c *cobra.Command, ef *evalFlags, file, role string, data eval.StoreReader) ([]byte, error) {
	evalOpts := ef.evalOptions()
	evalOpts.RouterPath = file

	vm, err := eval.New(evalOpts)
	if fe := (*eval.FileError)(nil); errors.As(err, &fe) {
		// The file may be any Jsonnet file, not only a router, so the error does
		// not call it one. A file that does not exist is a wrong argument from the
		// user, so it exits the same way as a file that raised an error.
		return nil, givenWrong(fmt.Errorf("%s: %w", role, err))
	}
	if err != nil {
		return nil, err // liar-side: exit 1
	}

	out, err := vm.EvaluateWith(ctx, data)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			fmt.Fprintf(c.ErrOrStderr(), "%s: %s did not finish within %s and was stopped\n", c.CommandPath(), file, ef.timeout)
			return nil, &exitCodeError{code: 4}
		}
		if _, ok := errors.AsType[*eval.InternalError](err); ok {
			// This is a failure in liar, not in the file. It exits 1, like any
			// other failure on liar's side.
			return nil, fmt.Errorf("internal error, a bug in liar: %w", err)
		}
		writeError(c.ErrOrStderr(), err)
		return nil, &exitCodeError{code: 3}
	}
	return out, nil
}
