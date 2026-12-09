package main

import (
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"
)

// twinOneIn sets the odds that the face is the evil twin: a red } in place of
// the blue {. The twin appears one time in this many.
const twinOneIn = 5

const (
	ansiBlue  = "\x1b[34m"
	ansiRed   = "\x1b[31m"
	ansiReset = "\x1b[0m"
)

// stdoutIsTerminal reports whether f is a terminal. It looks only at the file
// mode. An ioctl check needs a package for each platform, or a dependency, for
// a cosmetic feature. /dev/null is a character device too, but it is not a
// terminal.
func stdoutIsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil || !modeIsTerminal(runtime.GOOS, fi.Mode()) {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(fi, null)
}

// modeIsTerminal reports whether goos and mode describe a terminal. It is the
// file-mode half of stdoutIsTerminal. A Windows console is a character device
// that may not process ANSI escapes, and the mode cannot say whether it does.
// To enable them, liar would need golang.org/x/sys/windows, a dependency for a
// cosmetic feature. So Windows is never a terminal here, and it gets the bare
// version.
func modeIsTerminal(goos string, mode fs.FileMode) bool {
	return goos != "windows" && mode&fs.ModeCharDevice != 0
}

// colourAllowed reports whether environ allows colour. It follows no-color.org,
// which turns colour off when NO_COLOR is set and not empty. It also turns
// colour off for TERM=dumb, because a dumb terminal has no escapes.
func colourAllowed(environ []string) bool {
	return !slices.Contains(environ, "TERM=dumb") &&
		!slices.ContainsFunc(environ, func(kv string) bool {
			v, ok := strings.CutPrefix(kv, "NO_COLOR=")
			return ok && v != ""
		})
}

// printVersion writes the version to w. On a terminal that allows colour, the
// face "{:) liar" comes before it, with the brace in the terminal's own blue.
// In one run out of five the face is the evil twin, a red }. This is the one
// place where liar plays. The twin is printed once and never swapped back, so a
// terminal that cannot rewrite a line shows the same face as one that can.
// Anywhere else, printVersion writes the bare version string, which scripts
// read. Nothing here changes what liar serves.
func printVersion(w io.Writer, e env, version string) error {
	if !e.Terminal || !colourAllowed(e.Environ) {
		_, err := fmt.Fprintln(w, version)
		return err
	}
	colour, brace := ansiBlue, "{"
	if e.Draw(twinOneIn) == 0 {
		colour, brace = ansiRed, "}"
	}
	_, err := fmt.Fprintln(w, colour+brace+ansiReset+":) liar "+version)
	return err
}

// randomDraw returns a random number from 0 up to n, not including n. It is the
// draw that a real run makes.
func randomDraw(n int) int { return rand.IntN(n) } //nolint:gosec // the draw picks a joke on a version line and protects no secret
