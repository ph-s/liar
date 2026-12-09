package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/ph-s/liar/internal/eval"
)

// The flags of serve and mcp can also be set by a variable named after each.
// The name is LIAR_ and the flag name in upper case, with - as _ (--tls-ca-key
// is LIAR_TLS_CA_KEY).
//
// A variable configures a long-running process in a container. On a one-shot
// command, a variable would let the environment change what a script does. So
// the other commands have no variables except --var's and --var-file's, which
// bind what a router reads wherever one is evaluated.
//
// The names come from the command tree, so a flag added to serve later has its
// variable without anyone listing it.
const (
	envPrefix = "LIAR_"
	// routerVariable names the router file when none is given on the command
	// line, ahead of the default router lookup.
	routerVariable = "LIAR_FILE"
	// nameSuffix stands for the std.extVar name in a repeatable flag's
	// variable, LIAR_VAR_<name>, wherever one is shown.
	nameSuffix = "<name>"
)

// variableAnnotation marks a flag that has a variable. These are each of
// serve's and mcp's flags, marked by serveFlagSet. cobra's --help, which every
// command has, is never marked, because LIAR_HELP=1 would turn every command
// into its help.
const variableAnnotation = "liar.variable"

func setVariables(fs *pflag.FlagSet) {
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Name != "help" {
			_ = fs.SetAnnotation(f.Name, variableAnnotation, []string{"true"})
		}
	})
}

// exclusiveAnnotation names the group of mutually exclusive flags that a flag
// belongs to. A flag of the group on the command line sets aside the variables
// of the whole group. So an environment set for one choice never turns a
// command line that chooses another into a usage error. For example,
// LIAR_QUIET=1 with -v is verbose.
const exclusiveAnnotation = "liar.exclusive"

func setExclusive(fs *pflag.FlagSet, group string) {
	fs.VisitAll(func(f *pflag.Flag) { _ = fs.SetAnnotation(f.Name, exclusiveAnnotation, []string{group}) })
}

func exclusiveOf(f *pflag.Flag) string {
	if g := f.Annotations[exclusiveAnnotation]; len(g) > 0 {
		return g[0]
	}
	return ""
}

// variableOf returns the variable that sets f: LIAR_VAR_<name> for a repeatable
// flag, or "" for a flag with none.
func variableOf(f *pflag.Flag) string {
	if p, ok := variablePrefix(f); ok {
		return p + nameSuffix
	}
	if len(f.Annotations[variableAnnotation]) == 0 {
		return ""
	}
	return envPrefix + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
}

// variablePrefix returns the prefix of a repeatable flag's variables, and
// whether f is a repeatable flag. There is one variable per name,
// LIAR_VAR_<name>, instead of one list with a separator to escape.
func variablePrefix(f *pflag.Flag) (string, bool) {
	if _, ok := f.Value.(*varFlag); !ok {
		return "", false
	}
	return envPrefix + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_")) + "_", true
}

// liarVariables returns the LIAR_ variables in environ, by name.
func liarVariables(environ []string) map[string]string {
	vars := map[string]string{}
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(name, envPrefix) {
			vars[name] = value
		}
	}
	return vars
}

// applyVariables sets each flag of c that the command line left alone from its
// variable. It uses the flag's own Set, so liar parses and checks a variable as
// it would the flag. It runs after parsing and before the command's own checks.
// An empty variable counts as unset, because a compose file or a CI template
// often leaves a key empty.
func applyVariables(c *cobra.Command, vars map[string]string) error {
	setAside := map[string]bool{}
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if g := exclusiveOf(f); g != "" && f.Changed {
			setAside[g] = true
		}
	})
	var repeatable []*pflag.Flag
	var err error
	c.Flags().VisitAll(func(f *pflag.Flag) {
		name := variableOf(f)
		switch {
		case err != nil, name == "":
			return
		case strings.HasSuffix(name, nameSuffix):
			repeatable = append(repeatable, f)
			return
		case f.Changed, setAside[exclusiveOf(f)]:
			return
		}
		value := vars[name]
		if value == "" {
			return
		}
		if e := f.Value.Set(value); e != nil {
			err = usagef(c, "invalid value %q in %s, for --%s: %v", value, name, f.Name, e)
		}
	})
	if err != nil {
		return err
	}
	return applyRepeatable(c, repeatable, vars)
}

// applyRepeatable binds the names that LIAR_VAR_<name> and LIAR_VAR_FILE_<name>
// give. The name is the rest of the variable as written, with its case kept.
// std.extVar names are case-sensitive, and a lower-case variable name is legal
// in a shell, docker run -e, a compose file and an MCP client's env.
//
// The longer prefix wins, so LIAR_VAR_FILE_x is always --var-file x. The
// command line wins name by name, not flag by flag. Otherwise one --var would
// drop every LIAR_VAR_ variable.
func applyRepeatable(c *cobra.Command, flags []*pflag.Flag, vars map[string]string) error {
	if len(flags) == 0 {
		return nil
	}
	slices.SortFunc(flags, func(a, b *pflag.Flag) int { return len(variableOf(b)) - len(variableOf(a)) })
	type binding struct {
		flag     *pflag.Flag
		variable string
		value    string
	}
	byName := map[string]binding{}
	for _, variable := range slices.Sorted(maps.Keys(vars)) {
		for _, f := range flags {
			p, _ := variablePrefix(f)
			name, ok := strings.CutPrefix(variable, p)
			if !ok {
				continue
			}
			value := vars[variable]
			if name != "" && value != "" && !boundOnCommandLine(f, name) {
				if b, dup := byName[name]; dup {
					return usagef(c, "%s and %s both bind %q; set one", b.variable, variable, name)
				}
				byName[name] = binding{f, variable, value}
			}
			break
		}
	}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		b := byName[name]
		if err := b.flag.Value.Set(name + "=" + b.value); err != nil {
			return usagef(c, "invalid value %q in %s, for --%s: %v", b.value, b.variable, b.flag.Name, err)
		}
	}
	return nil
}

// boundOnCommandLine reports whether --var or --var-file bound name on the
// command line. Both flags share one evalFlags, so the answer from either flag
// covers both.
func boundOnCommandLine(f *pflag.Flag, name string) bool {
	_, ok := f.Value.(*varFlag).ef.bound[name]
	return ok
}

// knownVariables returns every variable that some command under root reads,
// sorted. These are LIAR_FILE, each flag's variable, and LIAR_VAR_<name> for
// the repeatable flags.
func knownVariables(root *cobra.Command) []string {
	known := []string{routerVariable}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if v := variableOf(f); v != "" && !slices.Contains(known, v) {
				known = append(known, v)
			}
		})
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	slices.Sort(known)
	return known
}

// inCompletion reports whether c is the generated completion command or one of
// the hidden requests that a generated script makes to cobra.
func inCompletion(c *cobra.Command) bool {
	for ; c != nil; c = c.Parent() {
		switch c.Name() {
		case "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			return true
		}
	}
	return false
}

// warnUnknown writes a warning for each LIAR_ variable that no command reads,
// with the nearest name it may have meant. A silently ignored typo is the
// classic bug of a setting made by variable.
//
// The warning never fails the command, so an environment shared with another
// version of liar still runs. liar does not warn about a variable that another
// command reads. So an image that sets LIAR_HOST for serve runs liar routes
// without a warning.
func warnUnknown(w io.Writer, root *cobra.Command, vars map[string]string) {
	known := knownVariables(root)
	var prefixes []string
	for _, v := range known {
		if p, ok := strings.CutSuffix(v, nameSuffix); ok {
			prefixes = append(prefixes, p)
		}
	}
	// Longest first. A binding is known by the longest prefix it has, and only
	// with a name after it, as applyRepeatable reads it.
	slices.SortFunc(prefixes, func(a, b string) int { return len(b) - len(a) })
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		if slices.Contains(known, name) {
			continue
		}
		if i := slices.IndexFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }); i >= 0 && len(name) > len(prefixes[i]) {
			continue
		}
		msg := "liar: warning: " + name + " is not a variable liar reads"
		if near := eval.Nearest(name, known); len(near) > 0 {
			msg += "; nearest: " + near[0]
		}
		fmt.Fprintln(w, msg)
	}
}

// fileArg returns the file a command reads. It is the positional file if there
// is one. Otherwise it is LIAR_FILE, used as a named file is. There is no
// fallback if that file is missing, because a setting that quietly falls
// through to another file is the hardest kind to debug. Otherwise it is the
// default router. liar looks up the default only then, so a named file never
// touches the filesystem to find it.
func (e env) fileArg(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	if f := liarVariables(e.Environ)[routerVariable]; f != "" {
		return f
	}
	return defaultRouterFile()
}

// environmentHelp returns the Environment section of c's help. It says how the
// variables shown with c's flags apply, with only the rules that concern c.
func environmentHelp(c *cobra.Command) string {
	var has, exclusive, repeatable bool
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || variableOf(f) == "" {
			return
		}
		has = true
		exclusive = exclusive || exclusiveOf(f) != ""
		_, ok := variablePrefix(f)
		repeatable = repeatable || ok
	})
	if !has {
		return ""
	}
	paras := []string{"A flag with a variable in brackets after it can also be set by that variable. The command line wins over a variable, and an empty variable is unset; a LIAR_ variable liar does not read is a warning."}
	if exclusive {
		paras = append(paras, "A flag on the command line also sets aside the variables of the flags it cannot be combined with: --quiet and --verbose; --tls, --tls-cert, --tls-key, --tls-ca and --tls-ca-key; --cors-none and --cors-any; --send-to and --send-to-any.")
	}
	if repeatable {
		paras = append(paras, "LIAR_VAR_<name> and LIAR_VAR_FILE_<name> bind std.extVar('<name>'), the name as written, case kept; a variable starting LIAR_VAR_FILE_ is always a file. --var and --var-file on the command line win name by name.")
	}
	if c.Annotations[routerAnnotation] != "" {
		paras = append(paras, routerVariable+" is the file when none is named, ahead of the default liar files.")
	}
	var b strings.Builder
	b.WriteString("\nEnvironment:\n")
	for i, p := range paras {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(hangingIndent("", p, 2))
	}
	return b.String()
}

// setBy returns how the value of c's flag name was given, for a message about
// it. The result is --name if the flag was on the command line, and its
// variable if not.
func setBy(c *cobra.Command, name string) string {
	if f := c.Flags().Lookup(name); f != nil && !f.Changed {
		return variableOf(f)
	}
	return "--" + name
}

// routerAnnotation marks a command whose file LIAR_FILE names.
const routerAnnotation = "liar.router"
