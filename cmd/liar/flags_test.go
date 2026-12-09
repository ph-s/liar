package main

import (
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// parse registers the evaluation flags as a command does, then parses args.
func parse(t *testing.T, args []string) (*evalFlags, error) {
	t.Helper()
	ef, fs := evalFlagSet("")
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return ef, err
	}
	return ef, nil
}

func TestEvalOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		args         []string
		wantExtVars  map[string]string
		wantExtCodes map[string]string
		wantStack    int
		wantErr      string // substring; empty means success
	}{
		{
			name:        "defaults",
			args:        nil,
			wantExtVars: map[string]string{},
		},
		{
			name:        "--var accumulates and splits on the first =",
			args:        []string{"--var", "env=prod", "--var", "url=http://x/?a=b"},
			wantExtVars: map[string]string{"env": "prod", "url": "http://x/?a=b"},
		},
		{
			name:        "--var keeps a comma in its value",
			args:        []string{"--var", "url=http://x/?a=b,c"},
			wantExtVars: map[string]string{"url": "http://x/?a=b,c"},
		},
		{
			name:        "--var accepts an empty value",
			args:        []string{"--var", "env="},
			wantExtVars: map[string]string{"env": ""},
		},
		{
			name:    "--var without an = is rejected",
			args:    []string{"--var", "env"},
			wantErr: `invalid argument "env" for "--var" flag: expected name=value`,
		},
		{
			name:    "--var with an empty name is rejected",
			args:    []string{"--var", "=prod"},
			wantErr: `expected name=value`,
		},
		{
			name:        "--var-file desugars to an import expression",
			args:        []string{"--var-file", "config=envs/dev.jsonnet"},
			wantExtVars: map[string]string{},
			// The expression matches go-jsonnet's getVarFile byte for byte:
			// `import @'...'`.
			wantExtCodes: map[string]string{"config": "import @'envs/dev.jsonnet'"},
		},
		{
			name: "a single quote in a --var-file path is doubled",
			args: []string{"--var-file", "c=weird'dir/x.jsonnet"},
			// The escaping matches go-jsonnet's getVarFile: ' becomes '' inside
			// @'...'.
			wantExtVars:  map[string]string{},
			wantExtCodes: map[string]string{"c": "import @'weird''dir/x.jsonnet'"},
		},
		{
			name:    "--var-file with an empty name is rejected",
			args:    []string{"--var-file", "=envs/dev.jsonnet"},
			wantErr: `invalid argument "=envs/dev.jsonnet" for "--var-file" flag: expected name=file`,
		},
		{
			name:    "the same name from --var and --var-file is rejected",
			args:    []string{"--var", "config=x", "--var-file", "config=envs/dev.jsonnet"},
			wantErr: `invalid argument "config=envs/dev.jsonnet" for "--var-file" flag: "config" is already bound by --var`,
		},
		{
			// The collision is caught in whichever order the flags come in. The
			// error names the flag that bound the name first.
			name:    "the collision is caught with --var-file before --var too",
			args:    []string{"--var-file", "config=envs/dev.jsonnet", "--var", "config=x"},
			wantErr: `invalid argument "config=x" for "--var" flag: "config" is already bound by --var-file`,
		},
		{
			name:    "the same name from two --var flags is rejected",
			args:    []string{"--var", "a=1", "--var", "a=2"},
			wantErr: `"a" is already bound by --var`,
		},
		{
			name:    "the same name from two --var-file flags is rejected",
			args:    []string{"--var-file", "config=a.jsonnet", "--var-file", "config=b.jsonnet"},
			wantErr: `"config" is already bound by --var-file`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ef, err := parse(t, tt.args)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("parse(%q) succeeded, want error containing %q", tt.args, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("parse(%q) error = %q, want substring %q", tt.args, err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse(%q): %v", tt.args, err)
			}
			opts := ef.evalOptions()
			if !reflect.DeepEqual(opts.ExtVars, tt.wantExtVars) {
				t.Errorf("ExtVars = %#v, want %#v", opts.ExtVars, tt.wantExtVars)
			}
			// evalOptions always returns a non-nil ExtCodes map. A test case
			// that says nothing about it expects an empty map.
			wantExtCodes := tt.wantExtCodes
			if wantExtCodes == nil {
				wantExtCodes = map[string]string{}
			}
			if !reflect.DeepEqual(opts.ExtCodes, wantExtCodes) {
				t.Errorf("ExtCodes = %#v, want %#v", opts.ExtCodes, wantExtCodes)
			}
			if opts.MaxStack != tt.wantStack {
				t.Errorf("MaxStack = %d, want %d", opts.MaxStack, tt.wantStack)
			}
		})
	}
}

// TestFlagValueErrorsAreUsageErrors checks that a flag's own value error is a
// usage error. So liar exits 2 for a malformed --var, and prints the error that
// names the flag.
func TestFlagValueErrorsAreUsageErrors(t *testing.T) {
	t.Parallel()
	_, err := parse(t, []string{"--var", "env"})
	if _, stderr, code := run(t, "eval", "--var", "env"); code != 2 || !strings.Contains(stderr, err.Error()) {
		t.Errorf("liar eval --var env: exit %d, stderr %q; want exit 2 and %q", code, stderr, err)
	}
}

// TestFlagsAroundTheFile checks that flags can come before, between or after
// the file. A second file is a usage error, and so is an unknown flag after it.
func TestFlagsAroundTheFile(t *testing.T) {
	greeting := testutil.Root(t, "testdata/eval/greeting.jsonnet")
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"flags before the file", []string{"--var", "who=x", greeting}, 0},
		{"flags after the file", []string{greeting, "--var", "who=x"}, 0},
		{"flags on both sides", []string{"--timeout", "5s", greeting, "--var", "who=x"}, 0},
		{"two files", []string{greeting, greeting, "--var", "who=x"}, 2},
		{"an unknown flag after the file", []string{greeting, "--nope"}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := run(t, append([]string{"eval"}, tt.args...)...)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\n%s", code, tt.wantCode, stderr)
			}
			if code == 0 && !strings.Contains(stdout, `"hello x"`) {
				t.Errorf("stdout = %s, want --var applied wherever it stood", stdout)
			}
		})
	}
}

// TestClockFlag checks that --clock reaches eval.Options as the clock it names.
// liar reads start when it parses the flag and keeps it in whole seconds. The
// real clock reads the machine's clock on every call.
func TestClockFlag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		want    func(now time.Time) bool
		wantErr string
	}{
		{"the default is frozen at eval's instant", nil, func(now time.Time) bool { return now.Equal(eval.DefaultInstant) }, ""},
		{"an instant freezes it there, in UTC", []string{"--clock", "2030-06-01T12:00:00+02:00"}, func(now time.Time) bool {
			return now.Equal(time.Date(2030, 6, 1, 10, 0, 0, 0, time.UTC)) && now.Location() == time.UTC
		}, ""},
		{"a fraction of a second is kept", []string{"--clock", "2030-06-01T12:00:00.25Z"}, func(now time.Time) bool { return now.Nanosecond() == 250_000_000 }, ""},
		{"start is about now, in whole seconds", []string{"--clock", "start"}, func(now time.Time) bool {
			return now.Nanosecond() == 0 && time.Since(now) >= 0 && time.Since(now) < time.Minute
		}, ""},
		{"real is the machine's clock", []string{"--clock", "real"}, func(now time.Time) bool { return time.Since(now) >= 0 && time.Since(now) < time.Minute }, ""},
		{"anything else is refused, naming the forms", []string{"--clock", "yesterday"}, nil, `invalid argument "yesterday" for "--clock" flag: "yesterday" is not an RFC 3339 instant such as 2025-01-01T00:00:00Z, start or real`},
		{"a date without a time is refused", []string{"--clock", "2030-06-01"}, nil, `is not an RFC 3339 instant`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ef, err := parse(t, tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("parse(%q) error = %v, want %q", tt.args, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse(%q): %v", tt.args, err)
			}
			if now := ef.evalOptions().Clock.Now(); !tt.want(now) {
				t.Errorf("--clock %q: the clock reads %s", tt.args, now.Format(time.RFC3339Nano))
			}
		})
	}

	// Two reads of the real clock advance. Two reads of start do not.
	for arg, wantSame := range map[string]bool{"start": true, "real": false} {
		ef, err := parse(t, []string{"--clock", arg})
		if err != nil {
			t.Fatal(err)
		}
		a := ef.evalOptions().Clock.Now()
		time.Sleep(2 * time.Millisecond)
		if b := ef.evalOptions().Clock.Now(); a.Equal(b) != wantSame {
			t.Errorf("--clock %s: two reads %s and %s, want same=%v", arg, a, b, wantSame)
		}
	}
}
