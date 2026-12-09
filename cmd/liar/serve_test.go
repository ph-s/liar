package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/server"
	"github.com/ph-s/liar/internal/testutil"
)

// parseServe registers serve's flags as the command does, then parses args.
func parseServe(t *testing.T, args []string) (*serveFlags, error) {
	t.Helper()
	sf, fs := serveFlagSet(servePort)
	fs.SetOutput(io.Discard)
	return sf, fs.Parse(args)
}

// waitForListening blocks until stderr has printed "listening on", or until the
// deadline passes.
func waitForListening(t *testing.T, stderr *lineWriter) {
	t.Helper()
	testutil.WaitFor(t, func() bool { return strings.Contains(stderr.String(), "listening on") }, 5*time.Second,
		func() string { return "server never came up; stderr:\n" + stderr.String() })
}

// anyAddr is the address that a serve started with --port 0 takes. It takes
// whatever port the OS gives it. Listening on a port found free beforehand
// would race with whatever else asks for one.
const anyAddr = "127.0.0.1:0"

// boundAddr waits for serve to announce itself. It returns the host:port that
// serve bound, taken from the "listening on" line. serve announces cleartext as
// a bare address, and TLS with its scheme.
func boundAddr(t *testing.T, stderr *lineWriter) string {
	t.Helper()
	waitForListening(t, stderr)
	_, rest, _ := strings.Cut(stderr.String(), "listening on ")
	line, _, _ := strings.Cut(rest, "\n")
	if _, addr, ok := strings.Cut(line, "://"); ok {
		return addr
	}
	return line
}

func TestServeOptionDefaults(t *testing.T) {
	sf, err := parseServe(t, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	opts := sf.options("liar.jsonnet", io.Discard)
	if !opts.Reload {
		t.Error("Reload default = false, want true (hot reload is on unless --no-reload)")
	}
	if !opts.CORS || opts.CORSAny {
		t.Error("CORS default: want it on for loopback origins only: a loopback mock that blocks a browser app is a first-hour papercut, and one that any site can read leaks what it holds")
	}
	if opts.Timeout != 30*time.Second {
		t.Errorf("Timeout default = %v, want 30s", opts.Timeout)
	}
	if opts.MaxBody != 1<<20 {
		t.Errorf("MaxBody = %d, want 1 MiB", opts.MaxBody)
	}
	if opts.Log != server.LogSummary || opts.Strict {
		t.Errorf("Log = %v, Strict = %v, want a line per request and Strict off", opts.Log, opts.Strict)
	}
}

func TestServeFlagsMap(t *testing.T) {
	sf, err := parseServe(t, []string{"--no-reload", "--verbose", "--cors-none", "--timeout", "2s", "--strict"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	opts := sf.options("liar.jsonnet", io.Discard)
	if opts.Reload {
		t.Error("--no-reload did not clear Reload")
	}
	if opts.Log != server.LogVerbose {
		t.Error("--verbose did not set LogVerbose")
	}
	if opts.CORS {
		t.Error("--cors-none did not clear CORS")
	}
	if opts.Timeout != 2*time.Second {
		t.Errorf("Timeout = %v, want 2s", opts.Timeout)
	}
	if !opts.Strict {
		t.Error("--strict did not set Strict")
	}
}

// TestServeLogLevel checks that --verbose and --quiet set the one log level, in
// each spelling of each.
func TestServeLogLevel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want server.LogLevel
	}{
		{nil, server.LogSummary},
		{[]string{"-q"}, server.LogQuiet},
		{[]string{"--quiet"}, server.LogQuiet},
		{[]string{"-v"}, server.LogVerbose},
		{[]string{"--verbose"}, server.LogVerbose},
	}
	for _, tt := range tests {
		sf, err := parseServe(t, tt.args)
		if err != nil {
			t.Fatalf("parse %v: %v", tt.args, err)
		}
		if got := sf.options("liar.jsonnet", io.Discard).Log; got != tt.want {
			t.Errorf("%v: Log = %v, want %v", tt.args, got, tt.want)
		}
	}
}

// TestServeSendPolicy checks that --send-to and --send-to-any reach the server
// as its send policy. With neither flag, only loopback is allowed. With
// --send-to, the hosts it names are allowed, however they were given. With
// --send-to-any, every host is allowed.
func TestServeSendPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want server.SendPolicy
	}{
		{nil, server.SendPolicy{}},
		{[]string{"--send-to", "app:3000"}, server.SendPolicy{Hosts: []string{"app:3000"}}},
		{[]string{"--send-to", "app:3000,hooks.internal"}, server.SendPolicy{Hosts: []string{"app:3000", "hooks.internal"}}},
		{[]string{"--send-to", "app", "--send-to=[::1]:9000"}, server.SendPolicy{Hosts: []string{"app", "[::1]:9000"}}},
		{[]string{"--send-to-any"}, server.SendPolicy{Any: true}},
	}
	for _, tt := range tests {
		sf, err := parseServe(t, tt.args)
		if err != nil {
			t.Fatalf("parse %v: %v", tt.args, err)
		}
		got := sf.options("liar.jsonnet", io.Discard).Send
		if got.Any != tt.want.Any || !slices.Equal(got.Hosts, tt.want.Hosts) {
			t.Errorf("%v: Send = %+v, want %+v", tt.args, got, tt.want)
		}
	}
}

// TestServeCORSFlags checks that --cors-none and --cors-any reach the server,
// and that the two together are a usage error. With neither, CORS answers a
// loopback origin only.
func TestServeCORSFlags(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args          []string
		cors, anyOrig bool
	}{
		{nil, true, false},
		{[]string{"--cors-none"}, false, false},
		{[]string{"--cors-any"}, true, true},
	}
	for _, tt := range tests {
		sf, err := parseServe(t, tt.args)
		if err != nil {
			t.Fatalf("parse %v: %v", tt.args, err)
		}
		if opts := sf.options("liar.jsonnet", io.Discard); opts.CORS != tt.cors || opts.CORSAny != tt.anyOrig {
			t.Errorf("%v: CORS %v, CORSAny %v, want %v, %v", tt.args, opts.CORS, opts.CORSAny, tt.cors, tt.anyOrig)
		}
	}
	_, stderr, code := run(t, "serve", "liar.jsonnet", "--cors-none", "--cors-any")
	if want := "liar serve: --cors-none and --cors-any cannot be combined"; code != 2 || !strings.Contains(stderr, want) {
		t.Errorf("exit %d, stderr %q; want exit 2 and %q", code, stderr, want)
	}
}

// TestServeSendToUsage checks that a --send-to value that is not a host, and the
// two send flags together, are usage errors. Each error names what was wrong.
func TestServeSendToUsage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"--send-to", "http://app:3000"}, `invalid argument "http://app:3000" for "--send-to" flag: "http://app:3000" is not a host`},
		{[]string{"--send-to", "app/hooks"}, `"app/hooks" is not a host`},
		{[]string{"--send-to", "app:0"}, `"app:0" has a port that is not a number from 1 to 65535`},
		{[]string{"--send-to", "app,"}, `"" is not a host`},
		{[]string{"--send-to", "app", "--send-to-any"}, "liar serve: --send-to and --send-to-any cannot be combined"},
	}
	for _, tt := range tests {
		_, stderr, code := run(t, append([]string{"serve", "liar.jsonnet"}, tt.args...)...)
		if code != 2 || !strings.Contains(stderr, tt.want) {
			t.Errorf("liar serve %v: exit %d, stderr %q; want exit 2 and %q", tt.args, code, stderr, tt.want)
		}
	}
}

// TestServeVerboseAndQuietConflict checks that passing both --verbose and
// --quiet is a usage error that names both, not a silent precedence rule. -v
// and -q are their shorthands. The two flags are one setting.
func TestServeVerboseAndQuietConflict(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"-v", "-q"}, {"--verbose", "--quiet"}, {"-vq"}} {
		_, stderr, code := run(t, append([]string{"serve", "liar.jsonnet"}, args...)...)
		if code != 2 || !strings.Contains(stderr, "liar serve: --verbose and --quiet cannot be combined") {
			t.Errorf("liar serve %v: exit %d, stderr %q; want exit 2 naming both flags", args, code, stderr)
		}
	}
}

// TestRunServeStrictExitsNonzero checks that --strict shuts the server down
// when a router fails only once a request forces it to, with exit 3, and when
// a route rejects a request, with exit 5. The test drives a real socket.
func TestRunServeStrictExitsNonzero(t *testing.T) {
	for _, tt := range []struct {
		name, router, marker, why string
		code                      int
	}{
		{"a config error", `{ '/bug': { GET: { body: (1 / 0) } } }`, "config-error",
			"liar serve: a config error was served under --strict; shutting down\n", 3},
		{"a rejection", `{ '/bug': { GET(req): (import 'liar/http.libsonnet').reject('no key') } }`, "rejected",
			"liar serve: a route rejected a request under --strict; shutting down\n", 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			router := filepath.Join(dir, "liar.jsonnet")
			if err := os.WriteFile(router, []byte(tt.router), 0o644); err != nil {
				t.Fatalf("write router: %v", err)
			}

			stderr, done := start(t, "serve", router, "--port", "0", "--strict", "-q")
			addr := boundAddr(t, stderr)

			resp, err := http.Get("http://" + addr + "/bug")
			if err != nil {
				t.Fatalf("GET /bug: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusInternalServerError {
				t.Fatalf("GET /bug status = %d, want 500", resp.StatusCode)
			}
			if resp.Header.Get("Liar") != tt.marker {
				t.Fatalf("Liar = %q, want %s", resp.Header.Get("Liar"), tt.marker)
			}
			if !strings.Contains(string(body), "RUNTIME ERROR") {
				t.Fatalf("body = %q, want the verbatim Jsonnet error", string(body))
			}

			select {
			case code := <-done:
				if code != tt.code || !strings.Contains(stderr.String(), tt.why) || !strings.Contains(stderr.String(), "RUNTIME ERROR") {
					t.Fatalf("liar serve exited %d, stderr:\n%s\nwant exit %d with the error and why", code, stderr.String(), tt.code)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("liar serve did not return after serving under --strict")
			}
		})
	}
}

// TestStrictEndsByTheKindOfError checks the exit code and the stderr line of a run that
// --strict ended after it served an error. A config error is the input's fault, 3. A rejection
// is the component's, 5. An internal error is liar's own, 1, as any failure on liar's side is,
// and its line says liar failed. No route can raise an internal error with a request, so the
// error is handed in, as it reaches serveOn from the server's ConfigErrors.
func TestStrictEndsByTheKindOfError(t *testing.T) {
	t.Parallel()
	internal := &eval.InternalError{Err: errors.New("(CRASH) kaboom")}
	tests := []struct {
		name       string
		err        error
		wantCode   int
		wantStderr string
	}{
		{"a config error", &eval.Error{Msg: "RUNTIME ERROR: boom"}, 3,
			"liar serve: a config error was served under --strict; shutting down\n"},
		{"a rejection", &eval.Error{Msg: "RUNTIME ERROR: no key", Rejected: true}, 5,
			"liar serve: a route rejected a request under --strict; shutting down\n"},
		{"an internal error", internal, 1,
			"liar serve: an internal error in liar was served under --strict; shutting down\n"},
		{"an internal error with the route's name on it", fmt.Errorf("route GET /x: %w", internal), 1,
			"liar serve: an internal error in liar was served under --strict; shutting down\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stderr strings.Builder
			code := report(&commandError{cmd: "liar serve", err: strictEnd(tt.err)}, &stderr)
			if code != tt.wantCode || stderr.String() != tt.wantStderr {
				t.Errorf("exit %d, stderr %q; want exit %d and %q", code, stderr.String(), tt.wantCode, tt.wantStderr)
			}
		})
	}
}

// TestRunServeStopsOnItsContext checks that Ctrl-C, as main delivers it, ends
// serve cleanly. serve says so and exits 0.
func TestRunServeStopsOnItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stderr := &lineWriter{}
	done := make(chan int, 1)
	go func() {
		done <- execute(ctx, []string{"serve", testutil.Root(t, "examples/minimal/liar.jsonnet"), "--port", "0", "-q"}, testEnv(io.Discard, stderr, "", nil))
	}()
	waitForListening(t, stderr)
	cancel()
	select {
	case code := <-done:
		if code != 0 || !strings.Contains(stderr.String(), "liar: shutting down\n") {
			t.Errorf("exit %d, stderr:\n%s\nwant exit 0 after saying it is shutting down", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("liar serve was still running 5 s after its context ended")
	}
}

// lineWriter is an io.Writer over a *strings.Builder, guarded by a mutex. The
// test goroutine can then read stderr while a command's goroutine writes to it.
type lineWriter struct {
	mu sync.Mutex
	w  strings.Builder
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

func (w *lineWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.String()
}

// TestRunServeStrictFailsFastOnBrokenRouter checks that --strict also covers a
// router that never loaded. serve prints the verbatim Jsonnet error at startup
// and exits 3, without binding a port.
func TestRunServeStrictFailsFastOnBrokenRouter(t *testing.T) {
	t.Parallel()
	router := filepath.Join(t.TempDir(), "liar.jsonnet")
	if err := os.WriteFile(router, []byte(`{ '/x': { GET: { body: undefinedName } } }`), 0o644); err != nil {
		t.Fatalf("write router: %v", err)
	}
	_, stderr, code := run(t, "serve", router, "--port", "0", "--strict", "-q")
	if code != 3 || !strings.Contains(stderr, "undefinedName") {
		t.Fatalf("exit %d, stderr:\n%s\nwant exit 3 and the verbatim Jsonnet error naming undefinedName", code, stderr)
	}
	if strings.Contains(stderr, "liar serve: ") {
		t.Errorf("stderr = %q: a Jsonnet error is printed unprefixed", stderr)
	}
	if strings.Contains(stderr, "listening on") {
		t.Fatalf("stderr = %q: --strict must not start listening on a router that did not load", stderr)
	}
}

// TestRunServeWarningsDoNotFailStrict checks that a warning never fails a load
// and never changes an exit code, even under --strict. --strict is about a
// router that cannot load. A router that warns loads fine, and liar serves it
// exactly as it was written.
func TestRunServeWarningsDoNotFailStrict(t *testing.T) {
	warned := testutil.Root(t, "testdata/routers/express.jsonnet")

	serving, _ := start(t, "serve", warned, "--port", "0", "--strict", "-q")
	addr := boundAddr(t, serving)
	if !strings.Contains(serving.String(), "liar: warning: ") {
		t.Errorf("a serving mock printed no warning:\n%s", serving.String())
	}
	// /u/:id declares "get", so a real GET is the 405 the warning is about.
	resp, err := http.Get("http://" + addr + "/u/:id")
	if err != nil {
		t.Fatalf("GET /u/:id: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /u/:id = %d, want 405: a warned route is still served as written", resp.StatusCode)
	}
}

// TestRunServeCORS checks the CORS flags against a real server. By default a
// preflight from a loopback origin gets a 204 with the origin echoed, and one
// from any other site gets an ordinary 405 with no CORS header, as every
// preflight does under --cors-none. --cors-any answers every origin.
func TestRunServeCORS(t *testing.T) {
	const local, other = "http://localhost:3000", "https://evil.example"
	for _, tc := range []struct {
		name       string
		extra      []string
		origin     string
		wantStatus int
	}{
		{"default, a loopback origin", nil, local, http.StatusNoContent},
		{"default, another origin", nil, other, http.StatusMethodNotAllowed},
		{"--cors-none", []string{"--cors-none"}, local, http.StatusMethodNotAllowed},
		{"--cors-any, another origin", []string{"--cors-any"}, other, http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stderr, _ := start(t, append([]string{"serve", testutil.Root(t, "examples/minimal/liar.jsonnet"), "--port", "0", "-q"}, tc.extra...)...)
			addr := boundAddr(t, stderr)

			req, _ := http.NewRequest(http.MethodOptions, "http://"+addr+"/health", nil)
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Access-Control-Request-Method", "GET")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("OPTIONS /health: %v", err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("preflight status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			gotOrigin := resp.Header.Get("Access-Control-Allow-Origin")
			if (tc.wantStatus == http.StatusNoContent) != (gotOrigin == tc.origin) {
				t.Fatalf("Access-Control-Allow-Origin = %q with status %d", gotOrigin, resp.StatusCode)
			}
		})
	}
}

// TestServeClosesAConnectionThatNeverFinishesItsHeaders checks that liar closes
// a connection that never finishes its request headers, and does not hold it
// for ever. net/http sets no limit of its own, and each such connection keeps a
// goroutine and a file descriptor.
func TestServeClosesAConnectionThatNeverFinishesItsHeaders(t *testing.T) {
	old := readHeaderTimeout
	readHeaderTimeout = 100 * time.Millisecond
	defer func() { readHeaderTimeout = old }()

	dir := t.TempDir()
	router := filepath.Join(dir, "liar.jsonnet")
	if err := os.WriteFile(router, []byte(`{ '/x': { GET: { body: { ok: true } } } }`), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := server.New(server.Options{Eval: eval.Options{RouterPath: router}, Log: server.LogQuiet, ErrOut: io.Discard})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan error, 1)
	var stderr lineWriter
	served := make(chan error, 1)
	go func() { served <- serveOn(context.Background(), ln, nil, srv, &stderr, stop) }()
	defer func() {
		stop <- nil
		if err := <-served; err != nil {
			t.Errorf("serve returned %v, want nil", err)
		}
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("GET /x HTTP/1.1\r\nHost: localhost\r\n")); err != nil { // no blank line
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(conn) // returns when the server closes the connection
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		t.Fatalf("the connection was still open 5s after a 100ms header timeout; read %q", b)
	}
}

// TestServeStopsWithAnOpenConnection checks that a connection with nothing in
// flight does not hold liar's shutdown. net/http's drain closes a connection
// left idle after a request at once, but waits up to 5 s for one that has
// never sent a request, and HTTP clients and browsers open such connections
// ahead of need. liar would then take the whole drain to exit after Ctrl-C or
// the end of an MCP session.
func TestServeStopsWithAnOpenConnection(t *testing.T) {
	tests := []struct {
		name string
		// sent is what the client writes before the server stops.
		sent string
	}{
		{"a connection that sent nothing", ""},
		{"a connection idle after a request", "GET /x HTTP/1.1\r\nHost: localhost\r\n\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			router := filepath.Join(dir, "liar.jsonnet")
			if err := os.WriteFile(router, []byte(`{ '/x': { GET: { body: { ok: true } } } }`), 0o644); err != nil {
				t.Fatal(err)
			}
			srv := server.New(server.Options{Eval: eval.Options{RouterPath: router}, Log: server.LogQuiet, ErrOut: io.Discard})
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			stop := make(chan error, 1)
			var stderr lineWriter
			served := make(chan error, 1)
			go func() { served <- serveOn(context.Background(), ln, nil, srv, &stderr, stop) }()

			conn, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			if tt.sent != "" {
				if _, err := io.WriteString(conn, tt.sent); err != nil {
					t.Fatal(err)
				}
				resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			} else {
				// The server has accepted the connection once a request on
				// another one is answered: the listener accepts in order. The
				// client is the test's own, and its connection is left idle.
				client := &http.Client{Transport: &http.Transport{}}
				resp, err := client.Get("http://" + ln.Addr().String() + "/x")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}

			start := time.Now()
			stop <- nil
			select {
			case err := <-served:
				if err != nil {
					t.Errorf("serve returned %v, want nil", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("serve was still running 10s after it was told to stop")
			}
			if took := time.Since(start); took > time.Second {
				t.Errorf("serve took %s to stop, held by a connection with nothing in flight", took)
			}
		})
	}
}

// TestServeStopsWhileAResponseWaits checks the case where liar is told to stop
// while a response is still waiting. Examples are a stream between two chunks,
// and a route in its delay. liar cuts that response, and it does not hold the
// shutdown. The connection closes with the response unfinished, so the client
// does not read it as whole. serve returns without an error.
func TestServeStopsWhileAResponseWaits(t *testing.T) {
	tests := []struct {
		name, path string
		// read is what the client has read when the server stops.
		read string
	}{
		{"a stream between two chunks", "/paced?ms=60000", "a"},
		{"a route in its delay", "/held?ms=60000", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := testutil.Root(t, "testdata/routers/stream.jsonnet")
			srv := server.New(server.Options{Eval: eval.Options{RouterPath: router}, Log: server.LogQuiet, ErrOut: io.Discard})
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var stderr lineWriter
			served := make(chan error, 1)
			go func() { served <- serveOn(ctx, ln, nil, srv, &stderr, nil) }()

			conn, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: localhost\r\n\r\n", tt.path); err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			br := bufio.NewReader(conn)
			var resp *http.Response
			if tt.read != "" {
				// Once the test has the first chunk, it knows the server is in
				// the wait before the second.
				if resp, err = http.ReadResponse(br, nil); err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				first := make([]byte, len(tt.read))
				if _, err := io.ReadFull(resp.Body, first); err != nil || string(first) != tt.read {
					t.Fatalf("first chunk = %q, %v, want %q", first, err, tt.read)
				}
			} else {
				// Nothing is written during a delay, so the client has nothing
				// to read that says the wait began. A short sleep is all the
				// test can do.
				time.Sleep(200 * time.Millisecond)
			}

			start := time.Now()
			cancel()
			select {
			case err := <-served:
				if err != nil {
					t.Errorf("serve returned %v, want nil", err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("serve was still running 4s after it was told to stop, held by the waiting response")
			}
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("serve took %s to stop, want it not to wait for the response", took)
			}

			// A stream cut mid-body ends without the chunk that closes it, which
			// a client reads as an unexpected end of the body. A response cut in
			// its delay is no bytes at all. It is not the empty 200 that
			// net/http would otherwise finish.
			if resp != nil {
				if _, err := io.ReadAll(resp.Body); !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Errorf("reading the rest of the stream: %v, want %v: it must not end as if it were whole", err, io.ErrUnexpectedEOF)
				}
			} else if rest, err := io.ReadAll(br); len(rest) != 0 || err != nil {
				t.Errorf("the client read %q, %v, want the connection closed with nothing written", rest, err)
			}
		})
	}
}

// TestServeWatchInterval checks that serve and mcp look at the router's files at
// most every DefaultWatchInterval, whether reload is on or off. liar looks at a
// router that failed to load either way.
func TestServeWatchInterval(t *testing.T) {
	for _, args := range [][]string{nil, {"--no-reload"}} {
		sf, err := parseServe(t, args)
		if err != nil {
			t.Fatalf("parse %v: %v", args, err)
		}
		if got := sf.options("liar.jsonnet", io.Discard).WatchInterval; got != server.DefaultWatchInterval {
			t.Errorf("%v: WatchInterval = %v, want %v", args, got, server.DefaultWatchInterval)
		}
	}
}

// TestListenOnAPortALiarHolds checks that a serve or an mcp that cannot bind a
// port served by another liar says so. The error names where that mock answers
// and says that it reloads, and the command exits 1. A port held by anything
// else gives the bind error alone.
func TestListenOnAPortALiarHolds(t *testing.T) {
	t.Parallel()
	minimal := testutil.Root(t, "examples/minimal/liar.jsonnet")
	held, err := net.Listen("tcp", anyAddr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() })

	plain, _ := start(t, "serve", "-q", "--port", "0", minimal)
	tlsMock, _ := start(t, "serve", "-q", "--tls", "--port", "0", minimal)
	plainAddr, tlsAddr := boundAddr(t, plain), boundAddr(t, tlsMock)

	tests := []struct {
		name string
		cmd  string
		addr string
		want string // "" for no word of a liar
	}{
		{"serve on a liar's port", "serve", plainAddr, "at http://" + plainAddr + ". Send your requests to it"},
		{"mcp on a liar's port", "mcp", plainAddr, "at http://" + plainAddr + ". Send your requests to it"},
		{"serve on a --tls liar's port", "serve", tlsAddr, "at https://" + tlsAddr + ". Send your requests to it"},
		{"serve on a port something else holds", "serve", held.Addr().String(), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, port, _ := net.SplitHostPort(tt.addr)
			_, stderr, code := run(t, tt.cmd, "--port", port, minimal)
			if code != 1 {
				t.Fatalf("exit %d, want 1:\n%s", code, stderr)
			}
			if !strings.Contains(stderr, "liar "+tt.cmd+": listen tcp "+tt.addr) {
				t.Errorf("stderr does not lead with the bind error:\n%s", stderr)
			}
			if tt.want == "" {
				if strings.Contains(stderr, "A liar is already serving") {
					t.Errorf("stderr names a liar on a port none holds:\n%s", stderr)
				}
				return
			}
			for _, want := range []string{tt.want, "reads its router again on every save", "liar mcp", "--port 0"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr does not say %q:\n%s", want, stderr)
				}
			}
		})
	}
}

// TestMissingRouter checks what liar says when a router file does not exist yet.
// It says what the mock does meanwhile. It adds a hint for each spec that liar
// import reads in the working folder, and only there, because that is where
// liar import writes. Any other load error gets none of this and says nothing
// more.
func TestMissingRouter(t *testing.T) {
	found := testutil.Root(t, "internal/openapi/testdata/found")
	t.Chdir(found)
	missing := &eval.FileError{Path: "liar.jsonnet", Err: os.ErrNotExist}
	wrapped := errors.Join(errors.New("liar file"), missing)
	const state = "no liar.jsonnet yet: every request is logged, and answered 500 until it exists, and it is read as soon as it does"
	tests := []struct {
		name   string
		err    error
		router string
		reload bool
		want   []string
	}{
		{"a spec here, reloading", wrapped, "liar.jsonnet", true, []string{
			state,
			"api.yaml here is an OpenAPI spec; liar import api.yaml writes a mock of it into this folder, which the running mock serves from the next request",
			"b.json here is an OpenAPI spec; liar import b.json writes a mock of it into this folder, which the running mock serves from the next request",
		}},
		{"a spec here, frozen", missing, filepath.Join(found, "liar.jsonnet"), false, []string{
			"no liar.jsonnet: every request is logged, and answered 500, and with --no-reload the file is not read until liar starts again",
			"api.yaml here is an OpenAPI spec; liar import api.yaml writes a mock of it into this folder",
			"b.json here is an OpenAPI spec; liar import b.json writes a mock of it into this folder",
		}},
		{"a router to be written elsewhere", missing, "nested/liar.jsonnet", true, []string{state}},
		{"a router that exists and does not load", errors.New("RUNTIME ERROR: x"), "liar.jsonnet", true, nil},
		{"no error", nil, "liar.jsonnet", true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := missingRouter(tt.err, tt.router, tt.reload)
			if !slices.Equal(got, tt.want) {
				t.Errorf("missingRouter:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// TestShellWord checks that a file name that a hint puts in a command can be
// pasted into a shell as it is.
func TestShellWord(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"openapi.yaml", "openapi.yaml"},
		{"specs/v1-api_2.json", "specs/v1-api_2.json"},
		{"my spec.yaml", "'my spec.yaml'"},
		{"it's.yaml", `'it'\''s.yaml'`},
		{"", "''"},
	}
	for _, tt := range tests {
		if got := shellWord(tt.in); got != tt.want {
			t.Errorf("shellWord(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestLoadErrorHasOneFormOnEveryPath checks that liar's own load error reads the
// same on every path that prints it. Examples of such an error are two patterns
// that tie, and a route that is not an object. The error comes after the
// command's name, as liar routes and --strict print it. A Jsonnet error stays
// bare on all of those paths.
func TestLoadErrorHasOneFormOnEveryPath(t *testing.T) {
	t.Parallel()
	ambiguous := testutil.Root(t, "testdata/routers/ambiguous.jsonnet")
	nonObject := testutil.Root(t, "testdata/routers/non-object.jsonnet")
	malformed := testutil.Root(t, "testdata/routers/malformed.jsonnet")

	tests := []struct {
		name   string
		args   []string
		router string
		want   string // the first line of the error as printed
	}{
		{"serve, a tie", []string{"serve"}, ambiguous, "liar serve: ambiguous routes"},
		{"serve, not an object", []string{"serve"}, nonObject, "liar serve: "},
		{"serve --strict, a tie", []string{"serve", "--strict"}, ambiguous, "liar serve: ambiguous routes"},
		{"routes, a tie", []string{"routes"}, ambiguous, "liar routes: ambiguous routes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			args := append(slices.Clone(tt.args), tt.router, "--port", "0")
			if tt.args[0] == "routes" {
				args = []string{"routes", tt.router}
			}
			var stderr string
			if slices.Contains(tt.args, "--strict") || tt.args[0] == "routes" {
				_, stderr, _ = run(t, args...)
			} else {
				serving, _ := start(t, args...)
				boundAddr(t, serving)
				stderr = serving.String()
			}
			if !strings.HasPrefix(stderr, tt.want) {
				t.Errorf("liar %v printed:\n%s\nwant it to begin %q", tt.args, stderr, tt.want)
			}
		})
	}

	t.Run("a Jsonnet error stays bare on serve", func(t *testing.T) {
		t.Parallel()
		serving, _ := start(t, "serve", malformed, "--port", "0")
		boundAddr(t, serving)
		if strings.Contains(serving.String(), "liar serve: ") {
			t.Errorf("liar serve printed a Jsonnet error with a prefix:\n%s", serving.String())
		}
	})
}
