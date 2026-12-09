package main

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// runEnv runs liar like run does, with environ as the process environment.
func runEnv(t *testing.T, environ []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errb lineWriter
	e := testEnv(&out, &errb, "", nil)
	e.Environ = environ
	code = execute(context.Background(), args, e)
	return out.String(), errb.String(), code
}

// eachFlag calls fn for every flag of every command that a user reaches,
// including help and completion, as cli.json lists them.
func eachFlag(fn func(c *cobra.Command, f *pflag.Flag)) {
	root := newRootCmd(testEnv(io.Discard, io.Discard, "", nil))
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if strings.HasPrefix(c.Name(), "__") {
			return
		}
		c.InitDefaultHelpFlag()
		c.Flags().VisitAll(func(f *pflag.Flag) { fn(c, f) })
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
}

// TestOnlyServeAndMCPFlagsHaveVariables checks which flags have a variable.
// These are the flags of serve and mcp except --help, and --var and --var-file
// on any command. No other flag has one.
func TestOnlyServeAndMCPFlagsHaveVariables(t *testing.T) {
	t.Parallel()
	eachFlag(func(c *cobra.Command, f *pflag.Flag) {
		v := variableOf(f)
		long := (c.Name() == "serve" || c.Name() == "mcp") && f.Name != "help"
		want := long || f.Name == "var" || f.Name == "var-file"
		switch {
		case want && v == "":
			t.Errorf("%s --%s has no variable", c.CommandPath(), f.Name)
		case !want && v != "":
			t.Errorf("%s --%s has the variable %s; only serve's and mcp's flags, --var and --var-file have one", c.CommandPath(), f.Name, v)
		}
	})
}

// envSample holds the values that a test sets a flag of one type to. It has a
// value for the variable and one for the command line, and how the flag's
// value reads back after each. It also has a value that does not parse, or ""
// if every value parses.
type envSample struct {
	env, envShown string
	cli, cliShown string
	bad           string
}

var envSamples = map[string]envSample{
	"bool":        {"true", "true", "false", "false", "maybe"},
	"string":      {"x", "x", "cli", "cli", ""},
	"int":         {"7", "7", "3", "3", "seven"},
	"duration":    {"5s", "5s", "2s", "2s", "soon"},
	"stringArray": {"1", "[n=1]", "n=cli", "[n=cli]", ""},
	"hosts":       {"app:3000,hooks", "[app:3000,hooks]", "cli", "[cli]", "http://app"},
}

// envSampleFor returns f's sample. It looks the sample up by name where the
// flag's type says too little. For example, --clock is a string that takes
// only an instant.
func envSampleFor(f *pflag.Flag) (envSample, bool) {
	if f.Name == "clock" {
		return envSample{"2001-02-03T04:05:06Z", "2001-02-03T04:05:06Z", "2002-01-01T00:00:00Z", "2002-01-01T00:00:00Z", "soon"}, true
	}
	s, ok := envSamples[f.Value.Type()]
	return s, ok
}

// TestVariablesSetFlags checks every flag that has a variable. The variable
// sets the flag when the command line does not. It loses to the flag when both
// are given. It counts as unset when empty. A value that does not parse is a
// usage error that names the variable.
func TestVariablesSetFlags(t *testing.T) {
	t.Parallel()
	type tc struct{ cmd, flag string }
	var cases []tc
	eachFlag(func(c *cobra.Command, f *pflag.Flag) {
		if variableOf(f) != "" {
			cases = append(cases, tc{c.CommandPath(), f.Name})
		}
	})
	if len(cases) == 0 {
		t.Fatal("no flag has a variable")
	}
	for _, tt := range cases {
		t.Run(tt.cmd+" --"+tt.flag, func(t *testing.T) {
			t.Parallel()
			path := strings.Fields(tt.cmd)[1:]
			// parsed returns the flag and the error from applying environ, after it
			// parses cmdline, as liar does before it runs the command.
			parsed := func(environ []string, cmdline ...string) (*pflag.Flag, error) {
				t.Helper()
				e := testEnv(io.Discard, io.Discard, "", nil)
				e.Environ = environ
				root := newRootCmd(e)
				c, _, err := root.Find(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := c.ParseFlags(cmdline); err != nil {
					t.Fatal(err)
				}
				return c.Flags().Lookup(tt.flag), root.PersistentPreRunE(c, nil)
			}
			f, _ := parsed(nil)
			s, ok := envSampleFor(f)
			if !ok {
				t.Fatalf("no sample value for a flag of type %s; add one to envSamples", f.Value.Type())
			}
			name := variableOf(f)
			if p, ok := strings.CutSuffix(name, "<name>"); ok {
				name = p + "n"
			}

			if f, err := parsed([]string{name + "=" + s.env}); err != nil || f.Value.String() != s.envShown {
				t.Errorf("%s=%s: --%s is %q, err %v; want %q", name, s.env, tt.flag, f.Value.String(), err, s.envShown)
			}
			if f, err := parsed([]string{name + "=" + s.env}, "--"+tt.flag+"="+s.cli); err != nil || f.Value.String() != s.cliShown {
				t.Errorf("%s=%s and --%s=%s: --%s is %q, err %v; want the command line's %q", name, s.env, tt.flag, s.cli, tt.flag, f.Value.String(), err, s.cliShown)
			}
			if f, err := parsed([]string{name + "="}); err != nil || f.Value.String() != f.DefValue {
				t.Errorf("%s empty: --%s is %q, err %v; want its default %q", name, tt.flag, f.Value.String(), err, f.DefValue)
			}
			if s.bad == "" {
				return
			}
			// liar import checks its spec argument before the variables and
			// never reads it.
			args := path
			if tt.cmd == "liar import" {
				args = slices.Concat(path, []string{"spec.yaml"})
			}
			_, stderr, code := runEnv(t, []string{name + "=" + s.bad}, args...)
			if code != 2 || !strings.Contains(stderr, name) || !strings.Contains(stderr, "--"+tt.flag) {
				t.Errorf("%s=%s: exit %d, stderr %q; want exit 2 naming %s and --%s", name, s.bad, code, stderr, name, tt.flag)
			}
		})
	}
}

// TestVariableGroups checks that a flag on the command line sets aside the
// variables of every flag it cannot be combined with. So an environment set for
// one setting never turns a command line into a usage error. With no flag of the
// group on the command line, liar checks the variables as it would the flags.
func TestVariableGroups(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		environ []string
		args    []string
		want    map[string]string // flag to its value after parsing
		wantErr string
	}{
		{"-v sets aside LIAR_QUIET", []string{"LIAR_QUIET=1"}, []string{"-v"},
			map[string]string{"verbose": "true", "quiet": "false"}, ""},
		{"-q sets aside LIAR_VERBOSE", []string{"LIAR_VERBOSE=true"}, []string{"-q"},
			map[string]string{"verbose": "false", "quiet": "true"}, ""},
		{"both from the environment", []string{"LIAR_QUIET=1", "LIAR_VERBOSE=1"}, nil,
			nil, "--verbose and --quiet cannot be combined"},
		{"a flag outside the group does not", []string{"LIAR_QUIET=1"}, []string{"--port", "0"},
			map[string]string{"quiet": "true"}, ""},
		{"--tls sets aside a certificate", []string{"LIAR_TLS_CERT=c.pem", "LIAR_TLS_KEY=k.pem"}, []string{"--tls"},
			map[string]string{"tls": "true", "tls-cert": "", "tls-key": ""}, ""},
		{"--tls-cert and --tls-key set aside LIAR_TLS", []string{"LIAR_TLS=1"}, []string{"--tls-cert", "c.pem", "--tls-key", "k.pem"},
			map[string]string{"tls": "false", "tls-cert": "c.pem"}, ""},
		{"--tls-ca sets aside LIAR_TLS_CA_KEY", []string{"LIAR_TLS_CA_KEY=k.pem"}, []string{"--tls-ca", "ca.pem"},
			nil, "--tls-ca and --tls-ca-key go together"},
		{"a pair from the environment", []string{"LIAR_TLS_CERT=c.pem", "LIAR_TLS_KEY=k.pem"}, nil,
			map[string]string{"tls-cert": "c.pem", "tls-key": "k.pem"}, ""},
		{"two certificates from the environment", []string{"LIAR_TLS=1", "LIAR_TLS_CA=ca.pem", "LIAR_TLS_CA_KEY=k.pem"}, nil,
			nil, "--tls, --tls-cert and --tls-ca each choose the certificate"},
		{"--send-to-any sets aside LIAR_SEND_TO", []string{"LIAR_SEND_TO=app:3000"}, []string{"--send-to-any"},
			map[string]string{"send-to-any": "true", "send-to": "[]"}, ""},
		{"--send-to sets aside LIAR_SEND_TO_ANY", []string{"LIAR_SEND_TO_ANY=1"}, []string{"--send-to", "app"},
			map[string]string{"send-to-any": "false", "send-to": "[app]"}, ""},
		{"both sends from the environment", []string{"LIAR_SEND_TO=app", "LIAR_SEND_TO_ANY=1"}, nil,
			nil, "--send-to and --send-to-any cannot be combined"},
		{"--cors-any sets aside LIAR_CORS_NONE", []string{"LIAR_CORS_NONE=1"}, []string{"--cors-any"},
			map[string]string{"cors-any": "true", "cors-none": "false"}, ""},
		{"both CORS flags from the environment", []string{"LIAR_CORS_NONE=1", "LIAR_CORS_ANY=1"}, nil,
			nil, "--cors-none and --cors-any cannot be combined"},
	}
	for _, cmd := range []string{"serve", "mcp"} {
		for _, tt := range tests {
			t.Run(cmd+" "+tt.name, func(t *testing.T) {
				t.Parallel()
				e := testEnv(io.Discard, io.Discard, "", nil)
				e.Environ = tt.environ
				root := newRootCmd(e)
				c, _, err := root.Find([]string{cmd})
				if err != nil {
					t.Fatal(err)
				}
				if err := c.ParseFlags(tt.args); err != nil {
					t.Fatal(err)
				}
				err = root.PersistentPreRunE(c, nil)
				if err == nil {
					err = c.PreRunE(c, nil)
				}
				switch {
				case tt.wantErr == "" && err != nil:
					t.Fatalf("unexpected error: %v", err)
				case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
					t.Fatalf("error %v, want one containing %q", err, tt.wantErr)
				}
				for name, want := range tt.want {
					if got := c.Flags().Lookup(name).Value.String(); got != want {
						t.Errorf("--%s = %q, want %q", name, got, want)
					}
				}
			})
		}
	}
}

// TestVarVariables checks that LIAR_VAR_<name> and LIAR_VAR_FILE_<name> bind the
// name as written, with its case kept. The longer prefix wins. The command line
// wins name by name. One name from both variables is refused, as one name from
// both flags is.
func TestVarVariables(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		environ         []string
		args            []string
		wantVar, wantVF string
		wantErr         string
	}{
		{"case kept", []string{"LIAR_VAR_scenario=empty", "LIAR_VAR_SCENARIO=full"}, nil,
			"[SCENARIO=full,scenario=empty]", "[]", ""},
		{"the longer prefix wins", []string{"LIAR_VAR_FILE_token=t.json"}, nil,
			"[]", "[token=t.json]", ""},
		{"a value may hold =", []string{"LIAR_VAR_q=a=b"}, nil,
			"[q=a=b]", "[]", ""},
		{"empty is unset", []string{"LIAR_VAR_x="}, nil,
			"[]", "[]", ""},
		{"the command line wins name by name", []string{"LIAR_VAR_x=env", "LIAR_VAR_y=env"}, []string{"--var", "x=cli"},
			"[x=cli,y=env]", "[]", ""},
		{"across both flags", []string{"LIAR_VAR_x=env"}, []string{"--var-file", "x=f.json"},
			"[]", "[x=f.json]", ""},
		{"one name from both variables", []string{"LIAR_VAR_x=1", "LIAR_VAR_FILE_x=f.json"}, nil,
			"", "", "LIAR_VAR_FILE_x and LIAR_VAR_x both bind \"x\""},
	}
	for _, cmd := range []string{"serve", "mcp", "routes", "eval"} {
		for _, tt := range tests {
			t.Run(cmd+" "+tt.name, func(t *testing.T) {
				t.Parallel()
				e := testEnv(io.Discard, io.Discard, "", nil)
				e.Environ = tt.environ
				root := newRootCmd(e)
				c, _, err := root.Find([]string{cmd})
				if err != nil {
					t.Fatal(err)
				}
				if err := c.ParseFlags(tt.args); err != nil {
					t.Fatal(err)
				}
				err = root.PersistentPreRunE(c, nil)
				if tt.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
						t.Fatalf("error %v, want one containing %q", err, tt.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if got := c.Flags().Lookup("var").Value.String(); got != tt.wantVar {
					t.Errorf("--var = %s, want %s", got, tt.wantVar)
				}
				if got := c.Flags().Lookup("var-file").Value.String(); got != tt.wantVF {
					t.Errorf("--var-file = %s, want %s", got, tt.wantVF)
				}
			})
		}
	}
}

// TestUnknownVariablesWarn checks that a LIAR_ variable that no command reads
// gets a warning on stderr, with the nearest name it may have meant. The warning
// never fails the command. A variable that another command reads gets no
// warning, and neither does a LIAR_VAR_ variable of any name.
func TestUnknownVariablesWarn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		environ []string
		want    string
	}{
		{"a typo", []string{"LIAR_POTR=8081"}, "liar: warning: LIAR_POTR is not a variable liar reads; nearest: LIAR_PORT\n"},
		{"nothing near", []string{"LIAR_ZZZZZZZZZZ=1"}, "liar: warning: LIAR_ZZZZZZZZZZ is not a variable liar reads\n"},
		{"one line each, in order", []string{"LIAR_TIMOUT=1s", "LIAR_CLOK=real"},
			"liar: warning: LIAR_CLOK is not a variable liar reads; nearest: LIAR_CLOCK\n" +
				"liar: warning: LIAR_TIMOUT is not a variable liar reads; nearest: LIAR_TIMEOUT\n"},
		{"the prefix with no name", []string{"LIAR_VAR=x"}, "liar: warning: LIAR_VAR is not a variable liar reads; nearest: LIAR_VAR_<name>\n"},
		{"empty, still named", []string{"LIAR_POTR="}, "liar: warning: LIAR_POTR is not a variable liar reads; nearest: LIAR_PORT\n"},
		// The variable of a flag that is gone, or of a flag on a one-shot
		// command, is a name like any other that liar does not read.
		{"a flag that is gone", []string{"LIAR_ADDR=:8080"}, "liar: warning: LIAR_ADDR is not a variable liar reads\n"},
		{"a one-shot command's flag", []string{"LIAR_STATELESS=1", "LIAR_JSON=1"}, "liar: warning: LIAR_JSON is not a variable liar reads\nliar: warning: LIAR_STATELESS is not a variable liar reads\n"},
		{"a file prefix with no name", []string{"LIAR_VAR_FILE_=x"}, "liar: warning: LIAR_VAR_FILE_ is not a variable liar reads; nearest: LIAR_VAR_FILE_<name>\n"},
		{"another command's", []string{"LIAR_HOST=0.0.0.0", "LIAR_SEND_TO_ANY=1", "LIAR_FILE=r.jsonnet"}, ""},
		{"a variable binding", []string{"LIAR_VAR_anything=1", "LIAR_VAR_FILE_x=f"}, ""},
		{"not liar's", []string{"LIAR=./liar", "LIARS=1", "liar_addr=1", "PATH=/bin"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := runEnv(t, tt.environ, "version")
			if code != 0 || stdout == "" || stderr != tt.want {
				t.Errorf("exit %d, stdout %q, stderr %q; want exit 0, the version, and stderr %q", code, stdout, stderr, tt.want)
			}
		})
	}
}

// TestHelpNamesVariables checks that the help of every command with a flag shows
// each flag's variable and says how the variables apply. The variables it shows
// are the ones that liar reads.
func TestHelpNamesVariables(t *testing.T) {
	t.Parallel()
	known := knownVariables(newRootCmd(testEnv(io.Discard, io.Discard, "", nil)))
	eachFlag(func(c *cobra.Command, f *pflag.Flag) {
		v := variableOf(f)
		if v == "" || c.Hidden {
			return
		}
		if !slices.Contains(known, v) {
			t.Errorf("%s --%s: %s is not among the variables liar reads", c.CommandPath(), f.Name, v)
		}
		var b strings.Builder
		writeHelp(&b, c)
		if !strings.Contains(b.String(), "[$"+v+"]") || !strings.Contains(b.String(), "\nEnvironment:\n") {
			t.Errorf("%s --help does not show [$%s] and an Environment section", c.CommandPath(), v)
		}
	})
}

// TestCompletionPrintsNoWarning checks that completion prints no warning about
// an unknown variable. A shell's completion runs liar on every tab, with the
// user's environment, and shows what liar prints on stderr under the prompt.
// A name that liar does not read is not worth that.
func TestCompletionPrintsNoWarning(t *testing.T) {
	t.Parallel()
	environ := []string{"LIAR_ADRR=:8080"}
	for _, args := range [][]string{
		{"completion", "bash"},
		{"completion", "zsh", "--no-descriptions"},
		{"__complete", "serve", "--a"},
		{"__completeNoDesc", "serve", "--a"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			// cobra's __complete adds a line of its own to stderr, so the test
			// looks for the warning, not for silence.
			stdout, stderr, code := runEnv(t, environ, args...)
			if code != 0 || stdout == "" || strings.Contains(stderr, "warning") {
				t.Errorf("exit %d, stderr %q; want exit 0, an answer, and no warning", code, stderr)
			}
		})
	}
}

// TestRootHelpSaysWhereTheVariablesAre checks that liar --help says where the
// variables are listed. A reader starts at liar --help, and it lists no flag of
// its own to carry the variables.
func TestRootHelpSaysWhereTheVariablesAre(t *testing.T) {
	t.Parallel()
	stdout, _, code := run(t, "--help")
	if code != 0 || !strings.Contains(stdout, "LIAR_ variable") {
		t.Errorf("exit %d; liar --help:\n%s\nwant it to say that each command's help lists its LIAR_ variables", code, stdout)
	}
}
