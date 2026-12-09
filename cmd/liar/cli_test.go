package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/ph-s/liar/internal/buildinfo"
	"github.com/ph-s/liar/internal/eval"
)

var update = flag.Bool("update", false, "rewrite testdata/help, testdata/cli.json, testdata/reference.md, testdata/import-layout.txt and the files a script's cmp reads")

// testEnv returns the env that a test runs liar in. If dir is "", liar uses the working
// directory of the process. If tr is nil, liar mcp has no transport.
func testEnv(stdout, stderr io.Writer, dir string, tr mcp.Transport) env {
	e := env{Stdout: stdout, Stderr: stderr, Dir: os.Getwd, Transport: func() mcp.Transport { return tr }}
	if dir != "" {
		e.Dir = func() (string, error) { return dir, nil }
	}
	return e
}

// run runs `liar args...` in the test process, the way main does. It returns what liar printed
// and the code that it would exit with.
func run(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return runIn(t, "", args...)
}

// runIn does what run does, with dir as the folder that init and import write into.
func runIn(t *testing.T, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errb lineWriter
	code = execute(context.Background(), args, testEnv(&out, &errb, dir, nil))
	return out.String(), errb.String(), code
}

// start runs a command that serves until it is stopped, such as liar serve. It returns the
// stderr of the command and a channel that delivers its exit code. At cleanup, start stops the
// command, as Ctrl-C would, and waits for it to return.
func start(t *testing.T, args ...string) (*lineWriter, <-chan int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stderr := &lineWriter{}
	code := make(chan int, 1)
	returned := make(chan struct{})
	go func() {
		code <- execute(ctx, args, testEnv(io.Discard, stderr, "", nil))
		close(returned)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-returned:
		case <-time.After(5 * time.Second):
			t.Errorf("liar %v was still running 5 s after it was stopped", args)
		}
	})
	return stderr, code
}

// TestReport checks that report maps every kind of failure to its exit code. It also checks
// that report prints what the command has not printed already. For a code that a command chose,
// it prints nothing. It prints a Jsonnet error verbatim and without a prefix. It prints any
// other error under the name of the command.
func TestReport(t *testing.T) {
	t.Parallel()
	trace := "RUNTIME ERROR: boom\n\tf.jsonnet:1:1-12\t$\n\tDuring evaluation\t"
	tests := []struct {
		name       string
		err        error
		wantCode   int
		wantStderr string
	}{
		{"ok", nil, 0, ""},
		{"usage", &usageError{cmd: "liar serve", msg: "-V is now --var"}, 2,
			"liar serve: -V is now --var\nrun 'liar serve --help' for its usage\n"},
		{"usage, wrapped as execute wraps it", &commandError{cmd: "liar eval", err: &usageError{cmd: "liar eval", msg: "expected one file, got 2 (a, b)"}}, 2,
			"liar eval: expected one file, got 2 (a, b)\nrun 'liar eval --help' for its usage\n"},
		{"the file was wrong", &commandError{cmd: "liar eval", err: &exitCodeError{code: 3}}, 3, ""},
		{"a timeout", &commandError{cmd: "liar routes", err: &exitCodeError{code: 4}}, 4, ""},
		{"a refusal", &commandError{cmd: "liar init", err: &exitCodeError{code: 1}}, 1, ""},
		{"a Jsonnet error, verbatim", &commandError{cmd: "liar serve", err: &eval.Error{Msg: trace}}, 1, trace + "\n"},
		{"liar's own bug", &commandError{cmd: "liar eval", err: fmt.Errorf("internal error, a bug in liar: %w", &eval.InternalError{Err: errors.New("nil map")})}, 1,
			"liar eval: internal error, a bug in liar: nil map\n"},
		{"anything else", &commandError{cmd: "liar serve", err: errors.New("listen tcp: address in use")}, 1,
			"liar serve: listen tcp: address in use\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr strings.Builder
			if got := report(tt.err, &stderr); got != tt.wantCode {
				t.Errorf("report = %d, want %d", got, tt.wantCode)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

// TestOldSpellingsNameTheirReplacement checks that a flag, written as liar spelled it before
// its flags took two dashes and their own names, is a usage error. The error names the flag as
// it is now. liar never parses the old spelling in silence as something else.
func TestOldSpellingsNameTheirReplacement(t *testing.T) {
	// No test reads this file. Each command line fails at the flag, before liar opens any file.
	const greeting = "greeting.jsonnet"
	tests := []struct {
		args []string
		want string
	}{
		// A flag that is gone, or was renamed, has no replacement to name: nothing is promised before 1.0.
		{[]string{"serve", "-addr", ":0"}, "liar serve: unknown flag: -addr\n"},
		{[]string{"serve", "liar.jsonnet", "-strict"}, "liar serve: unknown flag: -strict\n"},
		{[]string{"eval", "-V", "a=1", greeting}, "liar eval: unknown shorthand flag: 'V' in -V\n"},
		{[]string{"eval", "-ext-code-file", "a=b.json", greeting}, "liar eval: unknown flag: -ext-code-file\n"},
		{[]string{"eval", "--ext-code-file", "a=b.json", greeting}, "liar eval: unknown flag: --ext-code-file\n"},
		{[]string{"routes", "-max-stack", "9"}, "liar routes: unknown flag: -max-stack\n"},
		{[]string{"routes", "-timeout", "1s"}, "liar routes: unknown flag: -timeout\n"},
		{[]string{"routes", "-validate"}, "liar routes: unknown flag: -validate\n"},
		{[]string{"routes", "--validate"}, "liar routes: unknown flag: --validate\n"},
		{[]string{"import", "--check"}, "liar import: unknown flag: --check\n"},
		{[]string{"init", "--skill"}, "liar init: unknown flag: --skill\n"},
		{[]string{"init", "--builtins=x"}, "liar init: unknown flag: --builtins\n"},
		{[]string{"serve", "--addr", ":8080"}, "liar serve: unknown flag: --addr\n"},
		{[]string{"mcp", "--addr", ":0"}, "liar mcp: unknown flag: --addr\n"},
		{[]string{"eval", "--stack-limit", "9"}, "liar eval: unknown flag: --stack-limit\n"},
		{[]string{"serve", "-reload=false"}, "liar serve: unknown flag: -reload=false\n"},
		{[]string{"mcp", "--no-cors"}, "liar mcp: unknown flag: --no-cors\n"},
		{[]string{"serve", "-routes"}, "liar serve: unknown flag: -routes\n"},
		{[]string{"serve", "-no-reload"}, "liar serve: unknown flag: -no-reload\n"},
		{[]string{"serve", "-tls-ca-key", "k.pem"}, "liar serve: unknown flag: -tls-ca-key\n"},
		{[]string{"init", "-skill=x"}, "liar init: unknown flag: -skill=x\n"},
		{[]string{"import", "-violations", "spec.yaml"}, "liar import: unknown flag: -violations\n"},
		{[]string{"-version"}, "liar: unknown flag: -version\n"},
		// -v is a shorthand that mcp and serve have, so pflag alone would complain about "-alidate".
		{[]string{"mcp", "-validate"}, "liar mcp: unknown flag: -validate\n"},
		{[]string{"serve", "-éé"}, "liar serve: unknown flag: -éé\n"},
		// What follows -- is an argument, not a flag.
		{[]string{"serve", "--bogus", "--", "-addr"}, "liar serve: unknown flag: --bogus\n"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			stdout, stderr, code := run(t, tt.args...)
			if code != 2 || !strings.HasPrefix(stderr, tt.want) || stdout != "" {
				t.Errorf("exit %d, stderr %q, stdout %q; want exit 2 and stderr starting %q", code, stderr, stdout, tt.want)
			}
		})
	}
}

// TestUsageErrors checks that every usage error exits 2 and points at the help of the command.
// This holds whatever found the error: cobra, pflag, the value of a flag, or a check in the
// command.
func TestUsageErrors(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{nil, "Usage:\n  liar <command> [flags]\n"},
		{[]string{"nope"}, `liar: unknown command "nope"`},
		{[]string{"serv"}, `liar: unknown command "serv"; did you mean serve?`},
		{[]string{"serve", "a.jsonnet", "b.jsonnet"}, "liar serve: expected one file, got 2 (a.jsonnet, b.jsonnet)"},
		{[]string{"serve", "--bogus"}, "liar serve: unknown flag: --bogus"},
		{[]string{"serve", "--timeout", "soon"}, `liar serve: invalid argument "soon" for "--timeout" flag`},
		{[]string{"eval", "--var", "env"}, `liar eval: invalid argument "env" for "--var" flag: expected name=value`},
		{[]string{"serve", "--port", "65536"}, "liar serve: --port 65536: a port is 0 to 65535"},
		{[]string{"version", "extra"}, "liar version: takes no arguments, got extra"},
		{[]string{"docs", "a", "b"}, "liar docs: takes at most one topic, got a b"},
		{[]string{"help", "nope"}, `liar help: unknown command "nope"`},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			_, stderr, code := run(t, tt.args...)
			if code != 2 || !strings.Contains(stderr, tt.want) {
				t.Errorf("exit %d, stderr:\n%s\nwant exit 2 and %q", code, stderr, tt.want)
			}
		})
	}
}

// TestHelpGoesToStdout checks that help goes to stdout and exits 0, in every form in which a
// user can ask for it. Help is a request, not a mistake.
func TestHelpGoesToStdout(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}, {"help", "serve"}, {"serve", "-h"}, {"routes", "--help"}} {
		stdout, stderr, code := run(t, args...)
		if code != 0 || stderr != "" || !strings.Contains(stdout, "Usage:\n") {
			t.Errorf("liar %v: exit %d, stderr %q, stdout:\n%s\nwant the help on stdout and exit 0", args, code, stderr, stdout)
		}
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"version"}, {"--version"}} {
		stdout, stderr, code := run(t, args...)
		if code != 0 || stdout != buildinfo.Version()+"\n" || stderr != "" {
			t.Errorf("liar %v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()
	stdout, stderr, code := run(t, "completion", "bash")
	if code != 0 || !strings.Contains(stdout, "bash completion") || !strings.Contains(stdout, "__start_liar") {
		t.Errorf("liar completion bash: exit %d, stderr %q, %d bytes on stdout; want a bash script", code, stderr, len(stdout))
	}
	if root, _, _ := run(t, "--help"); strings.Contains(root, "completion") {
		t.Error("liar --help lists completion; it is meant to stay hidden")
	}
}

// helpCommands returns the name of every command that has a golden help file. The name "" is
// liar itself.
func helpCommands(t *testing.T) []string {
	t.Helper()
	names := []string{""}
	root := newRootCmd(testEnv(io.Discard, io.Discard, "", nil))
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		names = append(names, c.Name())
	}
	return names
}

// TestGoldenHelp checks what the --help of each command prints. After a deliberate change,
// go test -run TestGoldenHelp -update rewrites testdata/help.
func TestGoldenHelp(t *testing.T) {
	t.Parallel()
	for _, name := range helpCommands(t) {
		file := name
		if file == "" {
			file = "liar"
		}
		t.Run(file, func(t *testing.T) {
			args := []string{"--help"}
			if name != "" {
				args = []string{name, "--help"}
			}
			stdout, stderr, code := run(t, args...)
			if code != 0 || stderr != "" {
				t.Fatalf("liar %v: exit %d, stderr %q", args, code, stderr)
			}
			golden(t, filepath.Join("testdata", "help", file+".txt"), stdout)
		})
	}
}

// golden compares got with the file at path. Under -update, it rewrites the file instead.
func golden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; run go test ./cmd/liar -update to write it", err)
	}
	if got != string(want) {
		t.Errorf("%s is out of date; run go test ./cmd/liar -update and review the diff.\ngot:\n%s", path, got)
	}
}

// cliCommand and cliFlag hold the commands of testdata/cli.json, which also lists the MCP tools
// and the built-in libraries. The file is the binary's surface for whatever checks a page
// against it without running Go inside this module: systest/commands-exist.sh reads it to learn
// every command and flag, and a page that lists every feature is held to all of it.
type cliCommand struct {
	Name   string `json:"name"`
	Hidden bool   `json:"hidden,omitempty"`
	// FileEnv is the variable that names the command's file, when it has one.
	FileEnv string    `json:"file_env,omitempty"`
	Flags   []cliFlag `json:"flags"`
}

type cliFlag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Default   string `json:"default"`
	// Env is the variable that sets the flag. For a repeatable flag it is
	// LIAR_VAR_<name>.
	Env string `json:"env,omitempty"`
}

// cliCommands returns the commands of the tree as a user reaches them. It includes help and
// completion. It does not include __complete, which is internal to cobra.
func cliCommands() []cliCommand {
	root := newRootCmd(testEnv(io.Discard, io.Discard, "", nil))
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	var out []cliCommand
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if strings.HasPrefix(c.Name(), "__") {
			return
		}
		c.InitDefaultHelpFlag()
		cc := cliCommand{Name: c.CommandPath(), Hidden: c.Hidden, FileEnv: c.Annotations[routerAnnotation], Flags: []cliFlag{}}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			cc.Flags = append(cc.Flags, cliFlag{Name: f.Name, Shorthand: f.Shorthand, Type: f.Value.Type(), Default: f.DefValue, Env: variableOf(f)})
		})
		out = append(out, cc)
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	return out
}

func TestCLIJSON(t *testing.T) {
	t.Parallel()
	var tools []string
	for _, tw := range twins {
		if tw.tool != "" {
			tools = append(tools, tw.tool)
		}
	}
	b, err := json.MarshalIndent(map[string]any{
		"commands":  cliCommands(),
		"tools":     tools,
		"libraries": slices.Sorted(maps.Keys(eval.BuiltinFiles())),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, filepath.Join("testdata", "cli.json"), string(b)+"\n")
}

// TestShorthands checks that no flag but --verbose, --quiet and --help has a shorthand. One
// more shorthand would let an old one-dash spelling parse as that shorthand and a value.
func TestShorthands(t *testing.T) {
	t.Parallel()
	for _, c := range cliCommands() {
		for _, f := range c.Flags {
			if f.Shorthand != "" && !slices.Contains([]string{"verbose/v", "quiet/q", "help/h"}, f.Name+"/"+f.Shorthand) {
				t.Errorf("%s --%s has the shorthand -%s", c.Name, f.Name, f.Shorthand)
			}
		}
	}
}

// TestReferenceTables writes the flag table of each command and the table of the variables liar
// reads to testdata/reference.md, in the order and with the words help uses. Each table sits
// between the markers a page puts around it, <!-- cli-flags <command> --> and <!-- cli-env -->,
// so a page copies the block it needs from this file instead of rendering the table again.
func TestReferenceTables(t *testing.T) {
	t.Parallel()
	root := newRootCmd(testEnv(io.Discard, io.Discard, "", nil))
	var b strings.Builder
	for _, c := range root.Commands() {
		if c.Hidden {
			continue
		}
		fmt.Fprintf(&b, "<!-- cli-flags %s -->\n%s<!-- /cli-flags -->\n\n", c.Name(), flagTable(c))
	}
	fmt.Fprintf(&b, "<!-- cli-env -->\n%s<!-- /cli-env -->\n", variableTable(root))
	golden(t, filepath.Join("testdata", "reference.md"), b.String())
}

// bareURL matches a URL in a flag's usage. The table wraps it in <>, which every renderer links
// and markdownlint accepts, where help, which is plain text, keeps it bare.
var bareURL = regexp.MustCompile(`https?://[^\s,;)]*[^\s,;).]`)

// flagTable returns the flags of c as a Markdown table, in the order and with the words that
// its help uses. The table leaves out --help.
func flagTable(c *cobra.Command) string {
	var b strings.Builder
	b.WriteString("| flag | variable | meaning |\n|---|---|---|\n")
	for _, g := range flagGroups {
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if f.Hidden || f.Name == "help" || groupOf(f) != g {
				return
			}
			syntax := "`" + strings.TrimSpace(strings.ReplaceAll(flagSyntax(f), "-"+f.Shorthand+", ", "")) + "`"
			if f.Shorthand != "" {
				syntax = "`-" + f.Shorthand + "`, " + syntax
			}
			_, usage := pflag.UnquoteUsage(f)
			usage = bareURL.ReplaceAllString(usage, "<$0>")
			if def := shownDefault(f); def != "" {
				usage += "; `" + def + "` by default"
			}
			variable := "none"
			if v := variableOf(f); v != "" {
				variable = "`" + v + "`"
			}
			fmt.Fprintf(&b, "| %s | %s | %s |\n", syntax, variable, usage)
		})
	}
	return b.String()
}

// variableTable returns a table of every variable that liar reads. For each variable it gives
// the flag that it sets and the commands that read it, in the order in which help lists the
// commands.
func variableTable(root *cobra.Command) string {
	type row struct{ flag, cmds []string }
	rows := map[string]*row{}
	add := func(v, flag, cmd string) {
		r := rows[v]
		if r == nil {
			r = &row{}
			rows[v] = r
		}
		if flag != "" && !slices.Contains(r.flag, flag) {
			r.flag = append(r.flag, flag)
		}
		if !slices.Contains(r.cmds, cmd) {
			r.cmds = append(r.cmds, cmd)
		}
	}
	for _, c := range root.Commands() {
		if c.Hidden {
			continue
		}
		if v := c.Annotations[routerAnnotation]; v != "" {
			add(v, "", c.Name())
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if v := variableOf(f); v != "" && !f.Hidden {
				add(v, f.Name, c.Name())
			}
		})
	}
	var b strings.Builder
	b.WriteString("| variable | sets | read by |\n|---|---|---|\n")
	for _, v := range knownVariables(root) {
		r := rows[v]
		sets := "the file, when none is named"
		if len(r.flag) > 0 {
			sets = "`--" + strings.Join(r.flag, "`, `--") + "`"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", v, sets, strings.Join(r.cmds, ", "))
	}
	return b.String()
}
