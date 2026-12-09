package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/ph-s/liar/internal/eval"
)

// The help groups that a flag is listed under. See writeFlags.
const (
	groupAnnotation = "liar.group"
	groupEval       = "Evaluation"
	groupServer     = "Server"
	groupTLS        = "TLS"
)

// evalFlags are the flags that every command that evaluates a Jsonnet file
// shares: the variables a router reads with std.extVar, the timeout, and the
// mock's clock. The file itself is a positional argument.
//
// Jsonnet's stack limit has no flag. It is a fixed rule, not a setting. A flag
// removed after a release would break whoever set it, whereas a flag added
// later breaks no one.
type evalFlags struct {
	vars     map[string]string // --var: name to string value
	varFiles map[string]string // --var-file: name to the import expression bound
	files    []string          // --var-file's paths in order, for the reload watcher
	bound    map[string]string // every name either flag bound, to the flag that bound it
	timeout  time.Duration
	clock    clockFlag
}

// defaultTimeout is the default of --timeout. It also bounds a load that has no
// flag of its own, such as the check that `liar import` runs over what it wrote.
const defaultTimeout = 30 * time.Second

// evalFlagSet returns the shared flags and the set they are registered on.
// timeoutHelp says what --timeout does on the command it is shown on, because
// serve answers 504 where eval and routes exit 4.
func evalFlagSet(timeoutHelp string) (*evalFlags, *pflag.FlagSet) {
	ef := &evalFlags{vars: map[string]string{}, varFiles: map[string]string{}, bound: map[string]string{}}
	fs := newFlagSet("eval")
	fs.Var(&varFlag{ef: ef, name: "var"}, "var",
		"bind std.extVar('name') to the string value, given as `name=value`; repeatable")
	fs.Var(&varFlag{ef: ef, name: "var-file", file: true}, "var-file",
		"bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as `name=file`, the path relative to where liar runs; repeatable")
	fs.DurationVar(&ef.timeout, "timeout", defaultTimeout, timeoutHelp)
	fs.Var(&ef.clock, "clock",
		"what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 `instant`; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes")
	setGroup(fs, groupEval)
	return ef, fs
}

// newFlagSet returns a flag set that keeps its flags in the order they are
// added. Help lists them in that order.
func newFlagSet(name string) *pflag.FlagSet {
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.SortFlags = false
	return fs
}

func setGroup(fs *pflag.FlagSet, group string) {
	fs.VisitAll(func(f *pflag.Flag) { _ = fs.SetAnnotation(f.Name, groupAnnotation, []string{group}) })
}

// evalOptions turns the flags into eval.Options. The caller supplies
// RouterPath, because it comes from the positional file, not from a flag.
func (ef *evalFlags) evalOptions() eval.Options {
	return eval.Options{ExtVars: ef.vars, ExtCodes: ef.varFiles, ExtFiles: ef.files, Clock: ef.clock.clock}
}

// clockFlag is the value of --clock. liar reads start when it parses the flag,
// which is when liar starts, and keeps it in whole seconds. So a timestamp from
// it reads like one that a server writes. The zero value is eval's default
// clock, and the default that help shows is that clock's instant.
type clockFlag struct {
	arg   string
	clock eval.Clock
}

func (c *clockFlag) Type() string { return "string" }

func (c *clockFlag) String() string {
	if c.arg == "" {
		return eval.DefaultInstant.Format(time.RFC3339)
	}
	return c.arg
}

func (c *clockFlag) Set(arg string) error {
	switch arg {
	case "start":
		c.clock = eval.StartClock(time.Now().Truncate(time.Second))
	case "real":
		c.clock = eval.RealClock()
	default:
		t, err := eval.ParseInstant(arg)
		if err != nil {
			return fmt.Errorf("%w, start or real", err)
		}
		c.clock = eval.FrozenClock(t)
	}
	c.arg = arg
	return nil
}

// varFlag is the value of --var or --var-file. Set checks each value as it is
// parsed, so a malformed one is a usage error that names the flag. A name bound
// twice is refused across both flags. The flag is repeatable like pflag's
// StringArray. Like StringArray, and unlike StringSlice, it never splits a
// value on commas, which would cut --var url=http://x/?a=b,c in two.
type varFlag struct {
	ef   *evalFlags
	name string // the flag's own name, for the message about a name bound twice
	file bool   // --var-file rather than --var
	args []string
}

func (v *varFlag) Type() string { return "stringArray" }

func (v *varFlag) String() string { return "[" + strings.Join(v.args, ",") + "]" }

func (v *varFlag) Set(arg string) error {
	name, value, ok := strings.Cut(arg, "=")
	if !ok || name == "" {
		if v.file {
			return errors.New("expected name=file")
		}
		return errors.New("expected name=value")
	}
	// A name bound twice is refused. Upstream jsonnet lets the last one win
	// silently. Here, string and code variables live in two maps, so the winner
	// would depend on which map eval reads second.
	if by, dup := v.ef.bound[name]; dup {
		return fmt.Errorf("%q is already bound by --%s", name, by)
	}
	v.ef.bound[name] = v.name
	v.args = append(v.args, arg)
	if !v.file {
		v.ef.vars[name] = value
		return nil
	}
	// Bind an import expression, not a file read here. An error inside the
	// file then keeps its own path and line.
	v.ef.varFiles[name] = jsonnetImport("import", value)
	v.ef.files = append(v.ef.files, value)
	return nil
}

// jsonnetImport builds the `import @'path'` expression that --var-file binds
// as its value. It mirrors go-jsonnet's getVarFile byte for byte, including the
// doubling of a single quote inside the verbatim string. So the error frame is
// the one that Jsonnet itself would give a file it imported.
func jsonnetImport(verb, path string) string {
	return verb + " @'" + strings.ReplaceAll(path, "'", "''") + "'"
}

// oneFile accepts at most one positional file, which env.fileArg then reads.
func oneFile(c *cobra.Command, args []string) error {
	if len(args) > 1 {
		return usagef(c, "expected one file, got %d (%s)", len(args), strings.Join(args, ", "))
	}
	return nil
}

func noArgs(c *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usagef(c, "takes no arguments, got %s", strings.Join(args, " "))
	}
	return nil
}
