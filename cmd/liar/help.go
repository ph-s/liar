package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// helpWidth is the column at which help text wraps.
const helpWidth = 80

// writeHelp writes the help of c to w: its description, then its usage.
func writeHelp(w io.Writer, c *cobra.Command) {
	fmt.Fprintf(w, "%s\n\n", strings.TrimRight(c.Long, "\n"))
	writeUsage(w, c)
}

// writeUsage writes the usage of c to w. It writes the usage line, then the
// commands under c if it has any, then the flags in groups.
func writeUsage(w io.Writer, c *cobra.Command) {
	fmt.Fprintf(w, "Usage:\n  %s\n", c.UseLine())
	if c.HasAvailableSubCommands() {
		fmt.Fprintln(w, "\nCommands:")
		for _, sub := range c.Commands() {
			if sub.IsAvailableCommand() {
				fmt.Fprint(w, hangingIndent("  "+sub.Name(), sub.Short, 13))
			}
		}
	}
	writeFlags(w, c)
	fmt.Fprint(w, environmentHelp(c))
	if c.HasAvailableSubCommands() {
		// Only the root says where the variables are. The help of any other
		// command lists them beside its flags, and the subcommands of completion
		// have none.
		what := "a command's flags"
		if !c.HasParent() {
			what += " and the LIAR_ variable that sets each"
		}
		fmt.Fprintf(w, "\nRun '%s <command> --help' for %s.\n", c.CommandPath(), what)
	}
}

// flagGroups is the order in which help lists the flags, each under the title
// of its group. A flag with no group comes last, under "Flags".
var flagGroups = []string{groupServer, groupTLS, groupEval, ""}

func writeFlags(w io.Writer, c *cobra.Command) {
	type line struct{ syntax, usage string }
	groups := map[string][]line{}
	width := 0
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		syntax := flagSyntax(f)
		width = max(width, len(syntax))
		_, usage := pflag.UnquoteUsage(f)
		if def := shownDefault(f); def != "" {
			usage += " (default " + def + ")"
		}
		if v := variableOf(f); v != "" {
			usage += " [$" + v + "]"
		}
		g := groupOf(f)
		groups[g] = append(groups[g], line{syntax, usage})
	})
	for _, g := range flagGroups {
		if len(groups[g]) == 0 {
			continue
		}
		title := "Flags"
		if g != "" {
			title = g + " flags"
		}
		fmt.Fprintf(w, "\n%s:\n", title)
		for _, l := range groups[g] {
			fmt.Fprint(w, hangingIndent("  "+l.syntax, l.usage, width+5))
		}
	}
}

func groupOf(f *pflag.Flag) string {
	if g := f.Annotations[groupAnnotation]; len(g) > 0 {
		return g[0]
	}
	return ""
}

// flagSyntax returns how a flag is written in help. Examples are "-v, --verbose",
// "--host address", and "--name[=value]" for a flag whose value is optional.
func flagSyntax(f *pflag.Flag) string {
	s := "    --" + f.Name
	if f.Shorthand != "" {
		s = "-" + f.Shorthand + ", --" + f.Name
	}
	name, _ := pflag.UnquoteUsage(f)
	switch {
	case name == "":
	case f.NoOptDefVal != "":
		s += "[=" + name + "]"
	default:
		s += " " + name
	}
	return s
}

// shownDefault returns the default of a flag as help shows it. It returns ""
// for a default that is not worth showing: false, zero or empty.
func shownDefault(f *pflag.Flag) string {
	switch f.DefValue {
	case "", "false", "0", "[]":
		return ""
	}
	return f.DefValue
}

// hangingIndent returns head padded to indent columns, followed by text wrapped
// at helpWidth. Every line after the first starts at the same column. The
// result ends with a newline.
func hangingIndent(head, text string, indent int) string {
	var b strings.Builder
	line := fmt.Sprintf("%-*s", indent, head)
	start := len(line)
	for word := range strings.FieldsSeq(text) {
		if len(line) > start && len(line)+1+len(word) > helpWidth {
			b.WriteString(line + "\n")
			line = strings.Repeat(" ", indent)
			start = indent
		}
		if len(line) > start {
			line += " "
		}
		line += word
	}
	b.WriteString(line + "\n")
	return b.String()
}

// flagErrorFunc returns a function that turns a flag that does not parse into a
// usage error. An error from pflag names only the character that failed, such
// as -a for -addr, so the error names the whole flag from args instead.
func flagErrorFunc(args []string) func(*cobra.Command, error) error {
	return func(c *cobra.Command, err error) error {
		if _, ok := errors.AsType[*pflag.NotExistError](err); ok {
			if msg := unknownFlag(c, args); msg != "" {
				return usagef(c, "%s", msg)
			}
		}
		return usagef(c, "%s", err.Error())
	}
}

// unknownFlag returns the message about a flag that c does not have. It looks
// at the flags in args, which end at "--". It returns "" if the error should say
// what pflag said.
func unknownFlag(c *cobra.Command, args []string) string {
	if i := slices.Index(args, "--"); i >= 0 {
		args = args[:i]
	}
	// pflag reads -validate as the shorthands v, a, l and so on. Under serve's
	// -v, it would then complain about "-alidate".
	for _, a := range args {
		if notACluster(c, a) {
			return "unknown flag: " + a
		}
	}
	return ""
}

// notACluster reports whether arg has one dash and more than one letter, such
// as -validate, and is not shorthands run together, such as -vq.
func notACluster(c *cobra.Command, arg string) bool {
	if !strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "--") || len(arg) < 3 {
		return false
	}
	// The loop goes byte by byte because ShorthandLookup panics on a string
	// longer than one byte. A non-ASCII byte is not a shorthand anyway.
	for i := 1; i < len(arg); i++ {
		if f := c.Flags().ShorthandLookup(arg[i : i+1]); f == nil || f.Value.Type() != "bool" {
			return true
		}
	}
	return false
}
