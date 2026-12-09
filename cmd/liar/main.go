// Command liar runs a mock API server configured in Jsonnet.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/ph-s/liar/internal/buildinfo"
	"github.com/ph-s/liar/internal/eval"
)

// env holds everything a command uses to reach outside the process. main
// passes the real one. A test passes buffers, a temporary folder and an
// in-memory MCP transport, and runs the same command tree in-process.
type env struct {
	Stdout, Stderr io.Writer
	// Dir is the folder init and import write into.
	Dir func() (string, error)
	// Transport is what liar mcp speaks the protocol over.
	Transport func() mcp.Transport
	// Environ is the process environment, as os.Environ returns it, read once
	// when the process starts. In a test it is nil unless the test sets it.
	Environ []string
	// Terminal reports whether Stdout is a terminal. In a test it is false
	// unless the test sets it, which keeps the output of every test plain.
	Terminal bool
	// Draw returns a number in [0, n). liar version uses it to pick the face
	// it shows on a terminal. It is a field so that a test does not draw at
	// random.
	Draw func(n int) int
}

func realEnv() env {
	return env{
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		Dir:       os.Getwd,
		Transport: func() mcp.Transport { return stdioTransport(os.Stdin, os.Stdout) },
		Environ:   os.Environ(),
		Terminal:  stdoutIsTerminal(os.Stdout),
		Draw:      randomDraw,
	}
}

func main() {
	// serve and mcp shut down when ctx ends, which happens on Ctrl-C or a
	// SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := execute(ctx, os.Args[1:], realEnv())
	stop()
	os.Exit(code)
}

// execute runs one command line and returns the process exit code.
func execute(ctx context.Context, args []string, e env) int {
	root := newRootCmd(e) //nolint:contextcheck // the commands get ctx from ExecuteContextC; loading is bounded by --timeout, see loader.checks
	if args == nil {
		args = []string{} // cobra reads os.Args for a nil slice
	}
	root.SetArgs(args)
	root.SetFlagErrorFunc(flagErrorFunc(args))
	cmd, err := root.ExecuteContextC(ctx)
	if err != nil {
		err = &commandError{cmd: cmd.CommandPath(), err: err}
	}
	return report(err, e.Stderr)
}

const rootLong = `liar: deterministic mock APIs from plain configuration that agents write, people read, and tests trust.`

// keepCommandOrder turns off cobra's sorting of commands. The switch is a
// package-level variable in cobra, and tests build command trees in parallel.
// So it is written once, not by every newRootCmd.
var keepCommandOrder = sync.OnceFunc(func() { cobra.EnableCommandSorting = false })

// newRootCmd builds a fresh command tree from e, so that a test can run the
// real command line in-process. It uses cobra and not the standard flag
// package, which stops at the first positional argument and has no grouped
// help or completion. It does not use urfave/cli or kong, because users of gh,
// kubectl and docker already know cobra's behaviour.
func newRootCmd(e env) *cobra.Command {
	// The commands are listed in the order they are added, not alphabetically.
	// It is the order a new user meets them: start a mock, run it, check it,
	// look inside it, then the commands around it.
	keepCommandOrder()
	var showVersion bool
	vars := liarVariables(e.Environ)
	root := &cobra.Command{
		Use:  "liar <command>",
		Long: rootLong,
		Args: func(c *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			// The error is made here and not by cobra, because cobra's own
			// error for this case is untyped and would exit 1.
			msg := fmt.Sprintf("unknown command %q", args[0])
			if s := c.SuggestionsFor(args[0]); len(s) > 0 {
				msg += fmt.Sprintf("; did you mean %s?", s[0])
			}
			return usagef(c, "%s", msg)
		},
		RunE: func(c *cobra.Command, _ []string) error {
			if showVersion {
				return printVersion(c.OutOrStdout(), e, buildinfo.Version())
			}
			// A bare liar is a mistake, not a request for help. The usage goes
			// to stderr, and the exit code is the one for a usage error.
			writeHelp(c.ErrOrStderr(), c)
			return &exitCodeError{code: 2}
		},
		// Every command runs this, because none has its own. It applies the
		// variables after the command line is parsed and before the command's
		// own checks. The checks then see the flags as both sources set them.
		PersistentPreRunE: func(c *cobra.Command, _ []string) error {
			// A shell's completion runs liar on every tab and shows stderr under
			// the prompt. A warning about the environment is noise there.
			if !inCompletion(c) {
				warnUnknown(c.ErrOrStderr(), c.Root(), vars)
			}
			return applyVariables(c, vars)
		},
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.Flags().BoolVar(&showVersion, "version", false, "print the build version")
	root.SetOut(e.Stdout)
	root.SetErr(e.Stderr)
	root.SetFlagErrorFunc(flagErrorFunc(nil))
	root.SetHelpFunc(func(c *cobra.Command, _ []string) { writeHelp(c.OutOrStdout(), c) })
	root.SetUsageFunc(func(c *cobra.Command) error { writeUsage(c.OutOrStderr(), c); return nil })
	root.CompletionOptions.HiddenDefaultCmd = true
	// cobra's own help command answers an unknown topic with exit 0.
	root.SetHelpCommand(&cobra.Command{
		Use:    "help [command]",
		Short:  "print a command's help",
		Hidden: true,
		RunE: func(c *cobra.Command, args []string) error {
			target, rest, err := c.Root().Find(args)
			if err != nil || len(rest) > 0 {
				return usagef(c, "unknown command %q", strings.Join(args, " "))
			}
			return target.Help()
		},
	})

	root.AddCommand(
		newInitCmd(e),
		newImportCmd(e),
		newServeCmd(e),
		newMCPCmd(e),
		newCheckCmd(e),
		newTestCmd(e),
		newRoutesCmd(e),
		newEvalCmd(e),
		newDocsCmd(),
		newExportCmd(e),
		newVersionCmd(e),
	)
	for _, c := range root.Commands() {
		c.Flags().SortFlags = false
		if t, ok := twinOf(c.Name()); ok {
			if c.Annotations == nil {
				c.Annotations = map[string]string{}
			}
			c.Annotations[mcpToolAnnotation] = t.toolOrNone()
		}
	}
	return root
}

func newVersionCmd(e env) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "print the build version",
		Long:  "liar version: print the build version.\n\nExit codes: 0 ok, 2 usage.",
		Args:  noArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return printVersion(c.OutOrStdout(), e, buildinfo.Version())
		},
	}
}

// usageError is a command line that liar cannot run. Examples are an unknown
// command or flag, a flag value that does not parse, two files, and flags that
// do not go together. report exits 2 for it.
type usageError struct {
	cmd string // the command's path, such as "liar serve"
	msg string
}

func (e *usageError) Error() string { return e.msg }

func usagef(c *cobra.Command, format string, a ...any) error {
	return &usageError{cmd: c.CommandPath(), msg: fmt.Sprintf(format, a...)}
}

// exitCodeError carries a non-standard process exit code out of a command.
// Codes 3 and 4 mirror the Liar tags config-error and timeout, as 5
// (rejectedError) mirrors rejected. A pipeline can then tell "the input you
// gave is wrong" from "liar broke" and from "it is merely slow" without
// parsing output. When a command returns this error, any
// text it wants the user to see, such as a verbatim Jsonnet trace, is already
// on stderr.
type exitCodeError struct {
	code int
}

func (e *exitCodeError) Error() string { return fmt.Sprintf("exit %d", e.code) }

// inputError is a failure caused by what the user gave liar, such as a file
// that is missing or does not load, or a spec that does not read. report
// prints it like any other error and exits 3. Exit code 1 is kept for liar's
// own failures, so a script can tell "fix your input" from "liar broke" by the
// code alone.
type inputError struct{ err error }

func (e *inputError) Error() string { return e.err.Error() }
func (e *inputError) Unwrap() error { return e.err }

func givenWrong(err error) error { return &inputError{err: err} }

// commandError is an error that a command returned, together with the command
// it came from. report uses it to say which command failed.
type commandError struct {
	cmd string
	err error
}

func (e *commandError) Error() string { return e.cmd + ": " + e.err.Error() }
func (e *commandError) Unwrap() error { return e.err }

// report prints what a failed command has not printed yet and returns the
// exit code. The codes are 0 for success, 1 for a failure on liar's side, 2 for
// usage, 3 for an inputError and 5 for a rejectedError. A command can choose
// its own code, 3 or 4, through an exitCodeError.
func report(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	if usage, ok := errors.AsType[*usageError](err); ok {
		fmt.Fprintf(stderr, "%s: %s\nrun '%s --help' for its usage\n", usage.cmd, usage.msg, usage.cmd)
		return 2
	}
	if ece, ok := errors.AsType[*exitCodeError](err); ok {
		return ece.code
	}
	writeError(stderr, err)
	if _, ok := errors.AsType[*inputError](err); ok {
		return 3
	}
	if _, ok := errors.AsType[*rejectedError](err); ok {
		return 5
	}
	return 1
}

// writeError writes err to w, in the form liar shows a failure to a person.
// A Jsonnet error is written verbatim and without a prefix, whatever wraps it.
// liar's hint about it follows on a line of its own. The user fixes the file
// from the error's file, line and import stack, and a "liar serve: " prefix in
// front of a multi-line trace would get in the way. Any other error is written
// as its text reads, so an error wrapped in a commandError names its command.
func writeError(w io.Writer, err error) {
	if evalErr := (*eval.Error)(nil); errors.As(err, &evalErr) {
		err = evalErr
	}
	fmt.Fprintln(w, eval.WithHint(err))
}
