package server

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// The request log tags the errors of liar. `GET /bug 500 [liar:config-error]`
// is then legible next to a bare `GET /fake500 500` from the router file.

func TestRequestLogTagsServerErrors(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newTestServer(t, "envelope.jsonnet", Options{ErrOut: &buf})

	do(t, s, "GET", "/nope", "")
	do(t, s, "GET", "/static", "")

	// reportConfigError also copies the verbatim trace to ErrOut. The test keeps
	// only the request-log lines, which start with the method.
	var logLines []string
	for l := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if strings.HasPrefix(l, "GET ") {
			logLines = append(logLines, l)
		}
	}
	if len(logLines) != 2 {
		t.Fatalf("request-log lines = %d, want 2:\n%s", len(logLines), buf.String())
	}
	if !strings.HasPrefix(logLines[0], "GET /nope 404 ") || !strings.HasSuffix(logLines[0], " [liar:not-found]") {
		t.Fatalf("404 line = %q, want `GET /nope 404 <dur> [liar:not-found]`", logLines[0])
	}
	if strings.Contains(logLines[1], "[liar:") {
		t.Fatalf("200 line = %q, want no tag", logLines[1])
	}

	buf.Reset()
	do(t, s, "GET", "/boom", "")
	var boomLine string
	for l := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if strings.HasPrefix(l, "GET ") {
			boomLine = l
		}
	}
	if !strings.HasSuffix(boomLine, " [liar:config-error]") {
		t.Fatalf("500 line = %q, want a [liar:config-error] tag", boomLine)
	}
}

// A route that returns a 500 of its own is not an error of liar, so its log
// line stays bare. That is the purpose of the tag.
func TestRequestLogLeavesRouteStatusesBare(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newTestServer(t, "mimic.jsonnet", Options{ErrOut: &buf})

	do(t, s, "GET", "/fake-config-error", "")
	if strings.Contains(buf.String(), "[liar:") {
		t.Fatalf("log line = %q, want no tag for a route-produced 500", buf.String())
	}
}

func TestQuietSilencesTaggedLinesToo(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newTestServer(t, "envelope.jsonnet", Options{Log: LogQuiet, ErrOut: &buf})

	do(t, s, "GET", "/nope", "")
	do(t, s, "GET", "/static", "")
	if buf.Len() != 0 {
		t.Fatalf("log = %q, want nothing under -q", buf.String())
	}
}

// Each level keeps the operational events that it should. Each event is one
// line: "liar: " and the message. An error is written bare.
func TestOperationalLogByLevel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		level LogLevel
		want  string
	}{
		{LogQuiet, "liar: warn\nerror\n"},
		{LogSummary, "liar: info\nliar: warn\nerror\n"},
		{LogVerbose, "liar: info\nliar: warn\nerror\n"},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		s := &Server{opts: Options{Log: tt.level}, errOut: &buf}
		s.logNotice("info")
		s.logWarn("warn")
		s.logError("error")
		if buf.String() != tt.want {
			t.Errorf("level %d wrote %q, want %q", tt.level, buf.String(), tt.want)
		}
	}
}

// A reload is announced at the default level, byte for byte. -q drops the
// announcement together with the request lines.
func TestReloadAnnouncedUnlessQuiet(t *testing.T) {
	tests := []struct {
		level LogLevel
		want  bool
	}{
		{LogSummary, true},
		{LogQuiet, false},
	}
	for _, tt := range tests {
		router := filepath.Join(t.TempDir(), "liar.jsonnet")
		testutil.WriteFile(t, router, `{ '/a': { GET: { body: 1 } } }`)
		var buf bytes.Buffer
		s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, Log: tt.level, ErrOut: &buf})
		testutil.WriteFile(t, router, `{ '/a': { GET: { body: 2 } } }`)
		testutil.Bump(t, router)
		do(t, s, "GET", "/a", "")

		line := fmt.Sprintf("liar: reloaded %s\n", router)
		if got := strings.Contains(buf.String(), line); got != tt.want {
			t.Errorf("level %d: stderr %q, want the line %q: %v", tt.level, buf.String(), line, tt.want)
		}
	}
}

// The warnings of a reload are one block in the log. Requests that are answered
// while the router loads again write their own lines. None of those lines lands
// between two warnings of one load.
func TestReloadWarningsAreOneBlock(t *testing.T) {
	t.Parallel()
	const warnings = 5
	router := filepath.Join(t.TempDir(), "liar.jsonnet")
	write := func(gen int) {
		writeFileAtomically(t, router, fmt.Sprintf(`{
  checks:: ['problem %%d of gen %d' %% i for i in std.range(1, %d)],
  '/x': { GET: { body: %d } },
}`, gen, warnings, gen))
	}
	write(0)
	log := &slowTerminal{}
	s := New(Options{Eval: eval.Options{RouterPath: router}, Reload: true, VMs: 4, ErrOut: log})

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					do(t, s, "GET", "/x", "")
				}
			}
		})
	}
	for gen := 1; gen <= 5; gen++ {
		write(gen)
		testutil.WaitFor(t, func() bool { return strings.Count(log.String(), "problem 1 of") > gen }, 5*time.Second,
			func() string { return "the reload to gen " + fmt.Sprint(gen) })
	}
	close(stop)
	wg.Wait()

	// Two reloads can write their blocks back to back with no request line
	// between them. A run is therefore the warnings of one generation, and not
	// the warnings of one uninterrupted stretch.
	run, runGen := 0, ""
	for line := range strings.SplitSeq(log.String(), "\n") {
		gen := ""
		if strings.HasPrefix(line, "liar: warning: ") {
			gen = line[strings.LastIndex(line, " of gen ")+1:]
		}
		if gen != "" && gen == runGen {
			run++
			continue
		}
		if run != 0 && run != warnings {
			t.Fatalf("a block of %d warnings, want %d in one run:\n%s", run, warnings, log.String())
		}
		run, runGen = 0, gen
		if gen != "" {
			run = 1
		}
	}
	if !strings.Contains(log.String(), "GET /x 200") {
		t.Fatalf("no request line in the log, so nothing could interleave:\n%s", log.String())
	}
}

// slowTerminal is a log that takes a while to write a warning, as a scrolling
// terminal does. A request that waits on the lock for longer than a millisecond
// is then handed the lock as soon as it is free. Lines that are written under
// separate locks then interleave every time, and not once in a long while.
type slowTerminal struct{ lockedBuffer }

func (s *slowTerminal) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("liar: warning: ")) {
		time.Sleep(2 * time.Millisecond)
	}
	return s.lockedBuffer.Write(p)
}
