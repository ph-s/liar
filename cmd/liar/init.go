package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ph-s/liar/examples"
	"github.com/ph-s/liar/internal/openapi"
	"github.com/ph-s/liar/internal/scaffold"
)

const initLong = `liar init: start a mock from a working example.

  liar init                     list the examples
  liar init <example> [dir]     copy one into this folder, or into dir

The list ends naming each OpenAPI spec in the folder, with the liar import
command that writes a mock of it instead.

An example's files (liar.jsonnet and whatever data/, lib/ or schema/ it
imports) are copied as they are into [dir], the current folder by default,
which is created if it does not exist; from then on they are yours to edit.
An existing file is never overwritten: if any would be, liar init names each
one and writes nothing.

The agent skill and the built-in libraries are written by 'liar export'.

Exit codes: 0 ok, 1 a failure, refusing to overwrite a file included, 2 usage,
an unknown example included.`

func newInitCmd(e env) *cobra.Command {
	return &cobra.Command{
		Use:   "init [example] [dir]",
		Short: "copy a working example into this folder, or into dir",
		Long:  initLong,
		Args: func(c *cobra.Command, args []string) error {
			if len(args) > 2 {
				return usagef(c, "takes an example and at most one folder, got %s", strings.Join(args, " "))
			}
			return nil
		},
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) == 0 {
				dir, err := e.Dir()
				if err != nil {
					return err
				}
				listExamples(c.OutOrStdout(), openapi.SpecsIn(dir))
				return nil
			}
			dir, err := targetDir(e, args[1:])
			if err != nil {
				return err
			}
			return runInit(c, args[0], dir)
		},
	}
}

// runInit copies the example called name into dir. It copies the files and does
// not generate them, because a generator's options would be a format of liar's
// own for the user to learn.
func runInit(c *cobra.Command, name, dir string) error {
	files, err := examples.Files(name)
	if err != nil {
		return usagef(c, "%v", err)
	}
	if err := scaffold.Write(dir, files, c.OutOrStdout()); err != nil {
		return refused(c.ErrOrStderr(), "liar init", err)
	}
	return nil
}

// refused turns an error from scaffold.Write into an exit. If err is a refusal
// to overwrite, refused names each file in the way on a line of its own and
// exits 1. Any other error is returned as it is.
func refused(stderr io.Writer, cmd string, err error) error {
	var exists *scaffold.ExistsError
	if !errors.As(err, &exists) {
		return err
	}
	fmt.Fprintf(stderr, "%s: nothing was written; these files already exist:\n", cmd)
	for _, p := range exists.Paths {
		fmt.Fprintf(stderr, "  %s\n", p)
	}
	return &exitCodeError{code: 1}
}

// listExamples writes the examples to w, then each spec in the folder that liar
// import reads. An agent that gets a spec lists the examples to choose where to
// start, and the import is a better start for it.
func listExamples(w io.Writer, specs []string) {
	for _, n := range examples.Names() {
		fmt.Fprintf(w, "%-16s%s\n", n, examples.Purpose(n))
	}
	fmt.Fprintln(w, "\nliar init <example> [dir] copies one into this folder, or into dir.")
	for _, spec := range specs {
		fmt.Fprintln(w, sentence(specHint(spec, false)))
	}
}
