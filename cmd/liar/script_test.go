package main

import (
	"errors"
	"os/exec"
	"strconv"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/ph-s/liar/internal/testutil"
)

// TestMain makes `liar` a command that the scripts under testdata/script can run. The command
// is the test binary itself, run again, so a script goes through main and its exit code and
// not through execute alone.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){"liar": main})
}

// TestScript runs testdata/script/*.txtar. The -update flag rewrites the files that a `cmp`
// compares a script's output with, as it does for the help goldens.
func TestScript(t *testing.T) {
	t.Parallel()
	root := testutil.Root(t, "")
	testscript.Run(t, testscript.Params{
		Dir:           "testdata/script",
		UpdateScripts: *update,
		Setup: func(env *testscript.Env) error {
			env.Setenv("ROOT", root)
			return nil
		},
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			"exitcode": cmdExitCode,
		},
	})
}

// cmdExitCode runs a program, as exec does, and checks that it exits with one exit code, as in
// `exitcode 3 liar eval f.jsonnet`. The `!` of exec says only that the program failed, and the
// scripts for liar are about the exit code. The stdout and stderr of the program are available
// to the commands after it.
func cmdExitCode(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 2 {
		ts.Fatalf("usage: exitcode N program [args...]")
	}
	want, err := strconv.Atoi(args[0])
	if err != nil {
		ts.Fatalf("exitcode: %q is not a number", args[0])
	}
	got := 0
	var exit *exec.ExitError
	switch err := ts.Exec(args[1], args[2:]...); {
	case err == nil:
	case errors.As(err, &exit):
		got = exit.ExitCode()
	default:
		ts.Fatalf("exitcode: %v", err)
	}
	if got != want {
		ts.Fatalf("exit code = %d, want %d", got, want)
	}
}
