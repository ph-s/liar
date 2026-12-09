package main

import (
	"context"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/buildinfo"
)

// runFace runs liar with a stdout that the test declares to be a terminal or not. It replaces
// the draw, so no test rolls. It returns what liar wrote and the argument of each draw.
func runFace(t *testing.T, terminal bool, environ []string, draw int, args ...string) (stdout string, asked []int) {
	t.Helper()
	var out, errb lineWriter
	e := testEnv(&out, &errb, "", nil)
	e.Terminal = terminal
	e.Environ = environ
	e.Draw = func(n int) int { asked = append(asked, n); return draw }
	if code := execute(context.Background(), args, e); code != 0 || errb.String() != "" {
		t.Fatalf("liar %v: exit %d, stderr %q", args, code, errb.String())
	}
	return out.String(), asked
}

func TestVersionFace(t *testing.T) {
	t.Parallel()
	v := buildinfo.Version()
	plain := v + "\n"
	still := "\x1b[34m{\x1b[0m:) liar " + v + "\n"
	twin := "\x1b[31m}\x1b[0m:) liar " + v + "\n"
	tests := []struct {
		name      string
		terminal  bool
		environ   []string
		draw      int
		want      string
		wantDraws int
	}{
		{"piped", false, nil, 0, plain, 0},
		{"piped under a terminal's environment", false, []string{"TERM=xterm-256color"}, 0, plain, 0},
		{"NO_COLOR on a terminal", true, []string{"NO_COLOR=1"}, 0, plain, 0},
		{"TERM=dumb on a terminal", true, []string{"TERM=dumb"}, 0, plain, 0},
		{"NO_COLOR empty is unset", true, []string{"NO_COLOR="}, 1, still, 1},
		{"a terminal", true, []string{"TERM=xterm-256color"}, 1, still, 1},
		{"a terminal with no TERM", true, nil, 4, still, 1},
		{"the evil twin", true, []string{"TERM=xterm-256color"}, 0, twin, 1},
	}
	for _, tt := range tests {
		for _, args := range [][]string{{"version"}, {"--version"}} {
			t.Run(tt.name+" "+strings.Join(args, ""), func(t *testing.T) {
				t.Parallel()
				stdout, asked := runFace(t, tt.terminal, tt.environ, tt.draw, args...)
				if stdout != tt.want {
					t.Errorf("stdout %q; want %q", stdout, tt.want)
				}
				if len(asked) != tt.wantDraws || slices.ContainsFunc(asked, func(n int) bool { return n != 5 }) {
					t.Errorf("drew with %v; want %d draw(s) of 1 in 5", asked, tt.wantDraws)
				}
			})
		}
	}
}

// TestOnlyTheVersionHasAFace checks that everything else a terminal shows stays plain. The face
// belongs to the version output alone.
func TestOnlyTheVersionHasAFace(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--help"}, {"serve", "--help"}, {"routes", "--help"}} {
		stdout, asked := runFace(t, true, []string{"TERM=xterm"}, 0, args...)
		if strings.Contains(stdout, "\x1b") || len(asked) != 0 {
			t.Errorf("liar %v: stdout %q, drew %v; want plain help and no draw", args, stdout, asked)
		}
	}
}

// TestTerminalFromFileMode checks that a character device is a terminal everywhere but
// Windows. A Windows console is a terminal too, but it may not process the ANSI escapes of the
// brace, so the version is bare there.
func TestTerminalFromFileMode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		goos string
		mode fs.FileMode
		want bool
	}{
		{"linux", fs.ModeDevice | fs.ModeCharDevice, true},
		{"darwin", fs.ModeDevice | fs.ModeCharDevice, true},
		{"linux", fs.ModeNamedPipe, false},
		{"linux", 0, false},
		{"windows", fs.ModeDevice | fs.ModeCharDevice, false},
		{"windows", fs.ModeNamedPipe, false},
	}
	for _, tt := range tests {
		t.Run(tt.goos+" "+tt.mode.String(), func(t *testing.T) {
			t.Parallel()
			if got := modeIsTerminal(tt.goos, tt.mode); got != tt.want {
				t.Errorf("modeIsTerminal(%q, %v) = %v; want %v", tt.goos, tt.mode, got, tt.want)
			}
		})
	}
}
