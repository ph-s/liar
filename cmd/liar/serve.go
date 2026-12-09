package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/openapi"
	"github.com/ph-s/liar/internal/server"
)

// defaultRouter is the file `liar serve` and `liar eval` read when no file is
// named and none of defaultRouterFiles exists. The error then names the file a
// project is expected to have.
//
// Text a user reads calls the file the liar file. Go code keeps calling it the
// router (defaultRouter, eval.Options.RouterPath), so the code has one name for
// it. Renaming the identifiers was rejected: it touches some 60 files, and
// nothing a user sees depends on them.
//
// The old router.jsonnet and router.json are not in this list, and nothing
// falls back to them. Nothing was released under those names.
const defaultRouter = "liar.jsonnet"

// defaultRouterFiles is the order in which defaultRouterFile tries the files,
// folder by folder. A person sees the top level first, so a router there wins
// whatever its extension. .liar/ is the hidden fallback. It lets a package in a
// monorepo keep its mock out of its top level.
//
// Within a folder, Jsonnet wins over JSON. If someone renames a growing
// liar.json to liar.jsonnet, liar picks it up even with a stale liar.json
// beside it.
//
// Ordering by extension first (both .jsonnet files before either .json) was
// rejected. A liar.json at the top level would then lose to a
// .liar/liar.jsonnet that nobody sees.
var defaultRouterFiles = []string{
	defaultRouter,
	"liar.json",
	filepath.Join(".liar", defaultRouter),
	filepath.Join(".liar", "liar.json"),
}

// defaultRouterFile returns the file that serve and eval read when no file is
// named. It is the first of defaultRouterFiles that exists, or defaultRouter if
// none does. A file named on the command line is never redirected. Only this
// default is.
//
// liar never searches the directories above the current one. Walking up to a
// repo root was rejected, because which mock you get would then depend on where
// you stand.
func defaultRouterFile() string {
	for _, f := range defaultRouterFiles {
		if _, err := os.Stat(f); err == nil || !errors.Is(err, fs.ErrNotExist) {
			// The file exists, or the stat failed for a reason other than
			// "does not exist" (permissions, for example). Return this name
			// so the error shows against it, not behind the next name.
			return f
		}
	}
	return defaultRouter
}

// serveFlags holds the flags that `liar serve` and `liar mcp` share, because
// both run the same mock. It is separate from the commands so that options()
// (which turns the flags into a server.Options) can be unit-tested without
// binding a socket.
type serveFlags struct {
	eval      *evalFlags
	host      string
	port      int
	strict    bool
	quiet     bool
	verbose   bool
	noReload  bool
	corsNone  bool
	corsAny   bool
	tls       bool
	tlsCert   string
	tlsKey    string
	tlsCA     string
	tlsCAKey  string
	sendTo    hostsFlag
	sendToAny bool
}

// The default listen ports. serve uses a fixed port that a person types into
// curl. mcp uses any free port, because the routes tool gives its caller the
// URL.
const (
	servePort   = 8080
	mcpPort     = 0
	defaultHost = "127.0.0.1"
)

// serveFlagSet registers serve's flags, including the evaluation flags. It uses
// port as the default of --port.
//
// -v, -q and -h are the only shorthands any command has. So a long flag
// written with one dash always fails to parse, and the error can name its
// two-dash spelling. With a -s shorthand, --strict would instead parse as
// -s trict.
func serveFlagSet(port int) (*serveFlags, *pflag.FlagSet) {
	sf := &serveFlags{}
	ef, evalSet := evalFlagSet("stop a request's evaluation after this long and answer 504, and bound loading the router the same way, as a duration `d` such as 5s; 0 for no timeout")
	sf.eval = ef

	serverSet := newFlagSet("server")
	// The default is 127.0.0.1, not every interface. The server evaluates
	// arbitrary Jsonnet from the working directory with no authentication, so
	// binding wide by default would expose it to the network as soon as it
	// started. There are two flags instead of one host:port, because most
	// users change only the port, and --host 0.0.0.0 says what :8080 hid.
	serverSet.StringVar(&sf.host, "host", defaultHost, "listen on this `address`; 0.0.0.0 accepts connections from other machines")
	portHelp := "listen on this `port`; 0 for any free one, which the listening line names"
	if port == 0 {
		portHelp = "listen on this `port`; by default any free one, which the routes tool names"
	}
	serverSet.IntVar(&sf.port, "port", port, portHelp)
	serverSet.BoolVar(&sf.strict, "strict", false, "end the server on a router's error, at startup or at a later request, which still gets the error as its 500, and exit 3; or on a request a route rejected, and exit 5; or on an internal error of liar's, and exit 1")
	verbosity := newFlagSet("verbosity")
	verbosity.BoolVarP(&sf.quiet, "quiet", "q", false, "do not log requests")
	verbosity.BoolVarP(&sf.verbose, "verbose", "v", false, "log each request's headers, bodies and std.trace output as one block; prints Authorization and every other header verbatim, so keep it to a loopback mock; cannot be combined with --quiet")
	setExclusive(verbosity, "verbosity")
	serverSet.AddFlagSet(verbosity)
	serverSet.BoolVar(&sf.noReload, "no-reload", false, "do not watch the liar file and its imports; serve the snapshot loaded at startup")
	// Loopback origins are the default, as loopback is for --send-to, and
	// internal/server/cors.go says why. Two flags and no value, like --send-to-any.
	corsSet := newFlagSet("cors")
	corsSet.BoolVar(&sf.corsNone, "cors-none", false, "answer no CORS preflight and add no CORS headers; by default a browser app on a loopback origin, such as http://localhost:3000, can call the mock and a page from any other site cannot; cannot be combined with --cors-any")
	corsSet.BoolVar(&sf.corsAny, "cors-any", false, "answer CORS for a browser app on every origin, not only loopback, so any web page that can reach the mock can read its routes, though never /_liar/; cannot be combined with --cors-none")
	setExclusive(corsSet, "cors")
	serverSet.AddFlagSet(corsSet)
	// Loopback is the default, as it is for --host. server.SendPolicy says why.
	// There are two flags instead of a keyword in --send-to's list, because any
	// word chosen for "every host" is also a host name that someone can have.
	send := newFlagSet("send")
	send.Var(&sf.sendTo, "send-to", "let a route's send reach this `host` as well as loopback, on any port, or on one as host:port such as app:3000; comma-separated or repeated")
	send.BoolVar(&sf.sendToAny, "send-to-any", false, "let a route's send reach every host, not only loopback; cannot be combined with --send-to")
	setExclusive(send, "send")
	serverSet.AddFlagSet(send)
	setGroup(serverSet, groupServer)

	tlsSet := newFlagSet("tls")
	tlsSet.BoolVar(&sf.tls, "tls", false, "serve https with a self-signed certificate generated at startup, for localhost, 127.0.0.1 and ::1; clients must skip verification (curl -k), or use --tls-ca for a certificate they can trust")
	tlsSet.StringVar(&sf.tlsCert, "tls-cert", "", "serve https with this PEM certificate `file`, e.g. one from mkcert; needs --tls-key")
	tlsSet.StringVar(&sf.tlsKey, "tls-key", "", "the PEM private key `file` for --tls-cert")
	tlsSet.StringVar(&sf.tlsCA, "tls-ca", "", "serve https with a certificate signed from this PEM certificate authority `file` for whatever host name a client asks for, e.g. mkcert's rootCA.pem, so a client trusting it verifies any name it reaches the mock by; needs --tls-ca-key")
	tlsSet.StringVar(&sf.tlsCAKey, "tls-ca-key", "", "the PEM private key `file` for --tls-ca")
	setGroup(tlsSet, groupTLS)
	setExclusive(tlsSet, "tls")

	all := newFlagSet("serve")
	all.AddFlagSet(serverSet)
	all.AddFlagSet(tlsSet)
	all.AddFlagSet(evalSet)
	setVariables(all)
	return sf, all
}

// check rejects a combination of flags that the server cannot honour. --verbose
// and --quiet are one setting, not two booleans. Passing both is a usage error
// here, instead of a silent precedence rule at runtime.
func (sf *serveFlags) check(c *cobra.Command) error {
	if sf.verbose && sf.quiet {
		return usagef(c, "--verbose and --quiet cannot be combined; --verbose already prints what --quiet would hide")
	}
	if (sf.tlsCert == "") != (sf.tlsKey == "") {
		return usagef(c, "--tls-cert and --tls-key go together; pass both, or --tls for a self-signed certificate")
	}
	if (sf.tlsCA == "") != (sf.tlsCAKey == "") {
		return usagef(c, "--tls-ca and --tls-ca-key go together; pass both")
	}
	if sf.corsNone && sf.corsAny {
		return usagef(c, "--cors-none and --cors-any cannot be combined; pass one, or neither for loopback origins only")
	}
	if sf.sendToAny && len(sf.sendTo) > 0 {
		return usagef(c, "--send-to and --send-to-any cannot be combined; --send-to-any already allows every host --send-to names")
	}
	// Each flag chooses the certificate, so a second one would be ignored.
	if len(slices.DeleteFunc([]bool{sf.tls, sf.tlsCert != "", sf.tlsCA != ""}, func(b bool) bool { return !b })) > 1 {
		return usagef(c, "--tls, --tls-cert and --tls-ca each choose the certificate; pass one")
	}
	if sf.port < 0 || sf.port > 65535 {
		return usagef(c, "%s %d: a port is 0 to 65535", setBy(c, "port"), sf.port)
	}
	return nil
}

// addr returns the address that --host and --port name, for net.Listen.
func (sf *serveFlags) addr() string {
	return net.JoinHostPort(sf.host, strconv.Itoa(sf.port))
}

// options turns the parsed flags into a server.Options. file is the positional
// argument.
func (sf *serveFlags) options(file string, errOut io.Writer) server.Options {
	evalOpts := sf.eval.evalOptions()
	evalOpts.RouterPath = file
	logLevel := server.LogSummary
	switch {
	case sf.quiet:
		logLevel = server.LogQuiet
	case sf.verbose:
		logLevel = server.LogVerbose
	}
	return server.Options{
		Eval:   evalOpts,
		Log:    logLevel,
		ErrOut: errOut,
		Reload: !sf.noReload,
		// After a failed load, the server looks at the files again when they
		// change, whether or not --no-reload is given. So the interval is set
		// in both cases.
		WatchInterval: server.DefaultWatchInterval,
		MaxBody:       maxBody,
		Timeout:       sf.eval.timeout,
		CORS:          !sf.corsNone,
		CORSAny:       sf.corsAny,
		Strict:        sf.strict,
		Send:          server.SendPolicy{Any: sf.sendToAny, Hosts: sf.sendTo},
	}
}

// hostsFlag is the value of --send-to. It takes hosts comma-separated or by
// repeating the flag. Set checks each host as it is parsed, so a URL where a
// host belongs is a usage error that names the flag or its variable. Commas
// split here, unlike in --var's values, because a host never contains one.
type hostsFlag []string

func (h *hostsFlag) Type() string { return "hosts" }

func (h *hostsFlag) String() string { return "[" + strings.Join(*h, ",") + "]" }

func (h *hostsFlag) Set(arg string) error {
	for entry := range strings.SplitSeq(arg, ",") {
		entry = strings.TrimSpace(entry)
		if err := server.CheckSendTo(entry); err != nil {
			return err
		}
		*h = append(*h, entry)
	}
	return nil
}

// readHeaderTimeout is how long a client has to send its request headers.
// net/http sets no limit. Without one, a connection that never finishes its
// headers would hold a goroutine and a descriptor for ever, and --host 0.0.0.0
// offers that to the network. Only the headers are bounded. A body can be large
// and a route can be slow (--timeout bounds that), so no whole-request read or
// write timeout is set. It is a var so that a test can shorten it.
var readHeaderTimeout = 10 * time.Second

// maxBody is the largest request body, in bytes, that the server accepts. It is
// fixed at 1 MiB. A mock's routes read JSON documents, so a larger body is a
// client mistake and gets a 413.
const maxBody = 1 << 20

const serveLong = `liar serve: run the mock server.

liar serve serves a liar file over HTTP: by default the first that exists of
liar.jsonnet, liar.json, .liar/liar.jsonnet and .liar/liar.json. A
router named .json is plain JSON, and nothing in it runs. It prints "liar: listening on
<address>" and logs each request on stderr, and rebuilds when the router or
anything it imports changes.

It listens on 127.0.0.1:8080; --port changes the port, and --host 0.0.0.0
lets other machines reach the mock.

A router that does not load does not stop the server: every request is
answered with its error as a 500 until the file is fixed. --strict is for CI,
where that is the wrong behaviour: under it, a router's error ends the
server, at startup or at a later request, and exits 3. A router that does
not exist yet is the same, and each request is still logged, so the log
shows what a client sends before any route does; an OpenAPI spec in the
folder is named, with the liar import command that writes a mock of it. A
request that a route rejects with http.reject also ends it, after its 500,
and exits 5, so a job tells "the client sent the wrong thing" from "the
mock is broken" by the code alone. An internal error, which is a bug in liar
and not in the router, also ends it, after its 500, and exits 1.

Exit codes: 0 stopped by Ctrl-C or SIGTERM, 1 a failure on liar's side, the
port already in use and an internal error under --strict included, 2 usage,
3 under --strict, a router that is missing or does not load, at startup or
later, 5 under --strict, a route rejected a request.`

func newServeCmd(e env) *cobra.Command {
	sf, flags := serveFlagSet(servePort)
	c := &cobra.Command{
		Use:         "serve [file]",
		Short:       "run the mock server",
		Long:        serveLong,
		Args:        oneFile,
		Annotations: map[string]string{routerAnnotation: routerVariable},
		PreRunE:     func(c *cobra.Command, _ []string) error { return sf.check(c) },
		RunE: func(c *cobra.Command, args []string) error {
			stderr := c.ErrOrStderr()
			tlsCfg, err := sf.tlsConfig()
			if err != nil {
				return err
			}
			opts := sf.options(e.fileArg(args), stderr)
			opts.LoadErrorPrefix = c.CommandPath() + ": "
			srv, err := newServer(opts, stderr)
			if err != nil {
				return err
			}
			// Bind before announcing, so a port already in use never prints
			// "listening on" first.
			ln, err := listen(sf.addr())
			if err != nil {
				return err
			}
			return serveOn(c.Context(), ln, tlsCfg, srv, stderr, nil)
		},
	}
	c.Flags().AddFlagSet(flags)
	return c
}

// listen binds addr for serve or mcp. If the bind fails, liar asks what holds
// the address. A mock that answers its reserved path as liar does is a liar
// that already serves that port. Most often it is the liar mcp of the agent
// session that is now starting a second one. That mock reloads on every save,
// so the error tells the user to send requests to it, and says what stopping it
// would cost. "address already in use" alone reads as "kill what holds the
// port".
func listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, nil
	}
	if base, ok := liarAt(addr); ok {
		return nil, fmt.Errorf("%w\n"+
			"A liar is already serving there, at %s. Send your requests to it. It reads its router again on every save, "+
			"so there is nothing to restart. If it is an agent session's liar mcp, do not stop it. It is that session's "+
			"mock, and the session's tools stop with it. To run a second mock beside it, pass --port 0", err, base)
	}
	return nil, err
}

// liarAt returns the base URL of a liar that serves addr, and whether there is
// one. It sends a HEAD request to the store path and looks for liar's Liar
// marker in the answer. It asks plain http first, then https. For https it
// skips certificate verification, because a self-signed mock has no certificate
// that verifies. If addr has a wildcard or empty host, it asks 127.0.0.1.
func liarAt(addr string) (string, bool) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", false
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	client := &http.Client{
		// A liar on this machine answers in milliseconds. Whatever else holds
		// the port may never answer at all.
		Timeout: 500 * time.Millisecond,
		// The mock may be serving --tls with a certificate made at startup.
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // only asks whether a liar answers
	}
	for _, scheme := range []string{"http://", "https://"} {
		base := scheme + net.JoinHostPort(host, port)
		req, err := http.NewRequest(http.MethodHead, base+server.StorePath, nil)
		if err != nil {
			return "", false
		}
		req.Header.Set("User-Agent", "liar (asking who holds "+addr+")")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		_ = resp.Body.Close()
		if resp.Header.Get("Liar") != "" {
			return base, true
		}
	}
	return "", false
}

// newServer builds the server that serve and mcp both run. Under --strict, a
// router that does not load is the command's error, with exit 3, because the
// user gave that router. Otherwise liar prints the error and starts the server
// anyway. The server answers every request with a 500 until the file loads.
func newServer(opts server.Options, stderr io.Writer) (*server.Server, error) {
	srv := server.New(opts)
	if loadErr := srv.LoadError(); loadErr != nil {
		if opts.Strict {
			return nil, givenWrong(loadErr)
		}
		// The server has already printed the error, verbatim and unprefixed, as
		// it does for each later failed reload. This code only says what
		// follows.
		if missing := missingRouter(loadErr, opts.Eval.RouterPath, opts.Reload); missing != nil {
			fmt.Fprintf(stderr, "liar: %s\n", missing[0])
			for _, hint := range missing[1:] {
				fmt.Fprintln(stderr, eval.HintPrefix+hint)
			}
		} else {
			fmt.Fprintf(stderr, "liar: router is broken; every request will return 500 until it loads\n")
		}
	}
	return srv, nil
}

// missingRouter returns what serve says, and what mcp's instructions say, when
// the router file does not exist. It returns nil if the file exists. The first
// line says what the mock does meanwhile. Then comes a hint for each spec in the
// folder that liar import reads.
//
// An agent that wants to see what a client sends reaches for a socket listener
// of its own. A mock with no router already logs every request, so the first
// line says so. A spec found beside the router is named, not imported. Writing
// a whole mock into a folder is for liar import to do when asked, not a side
// effect of starting serve.
func missingRouter(loadErr error, router string, reload bool) []string {
	if !errors.Is(loadErr, fs.ErrNotExist) {
		return nil
	}
	name := filepath.Base(router)
	state := "no " + name + " yet: every request is logged, and answered 500 until it exists, and it is read as soon as it does"
	if !reload {
		state = "no " + name + ": every request is logged, and answered 500, and with --no-reload the file is not read until liar starts again"
	}
	out := []string{state}
	// liar import writes into the working folder, so a spec there only leads
	// to this router if the router is to be written there too.
	dir, err := filepath.Abs(filepath.Dir(router))
	if wd, wdErr := os.Getwd(); err != nil || wdErr != nil || dir != wd {
		return out
	}
	for _, spec := range openapi.SpecsIn(dir) {
		out = append(out, specHint(spec, reload))
	}
	return out
}

// specHint returns a hint that spec, a file in the working folder, is one that
// liar import reads, with the command that imports it. served says whether a
// running mock picks up the router that the command writes.
func specHint(spec string, served bool) string {
	hint := spec + " here is an OpenAPI spec; liar import " + shellWord(spec) + " writes a mock of it into this folder"
	if served {
		hint += ", which the running mock serves from the next request"
	}
	return hint
}

// shellWord returns s quoted for a POSIX shell if it needs quoting, so that a
// command a hint names can be pasted as it is.
func shellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-/+") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// unusedConns closes, when the server shuts down, each connection that has not
// sent a request. net/http's drain closes a connection left idle after a request
// at once, but treats one that never sent a request as busy until it is 5 s old.
// HTTP clients and browsers open such connections ahead of need, and one of them
// would hold liar's exit for the whole drain. It has nothing in flight, so
// closing it loses nothing. A shorter drain was rejected: it would also cut a
// request that is still being answered.
type unusedConns struct {
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	draining bool
}

// track is the server's ConnState hook.
func (u *unusedConns) track(c net.Conn, state http.ConnState) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if state != http.StateNew {
		delete(u.conns, c)
		return
	}
	// The listener can still hand over a connection while the drain begins.
	if u.draining {
		_ = c.Close()
		return
	}
	u.conns[c] = struct{}{}
}

// closeAll closes the connections that have sent no request, and every one
// accepted after it. net/http counts a connection as busy once the headers of
// its first request are read, so a first request whose headers are still
// arriving is cut, as one sent just after the listener closes is refused.
func (u *unusedConns) closeAll() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.draining = true
	for c := range u.conns {
		_ = c.Close()
	}
	clear(u.conns)
}

// serveOn serves srv on ln. It returns when the listener fails, ctx ends,
// --strict serves a config error, a rejection or an internal error, or stop delivers. Except when the listener
// fails, it shuts the server down first. main ends
// ctx on a signal. stop is how mcp ends the mock with its session. serve passes
// nil, a channel that never delivers. A nil tlsCfg serves cleartext.
func serveOn(ctx context.Context, ln net.Listener, tlsCfg *tls.Config, srv *server.Server, stderr io.Writer, stop <-chan error) error {
	// net/http's own complaints, above all a TLS handshake that a client gave
	// up on, read like every other line liar writes, not like a timestamped
	// log line from somewhere else.
	httpSrv := &http.Server{Handler: srv, ErrorLog: log.New(stderr, "liar: ", 0), ReadHeaderTimeout: readHeaderTimeout}
	unused := &unusedConns{conns: map[net.Conn]struct{}{}}
	httpSrv.ConnState = unused.track
	announced := ln.Addr().String()
	if tlsCfg != nil {
		ln = tls.NewListener(ln, tlsCfg)
		// Cleartext keeps its bare address, which the docs and every script
		// already read. https says so, or a client would try http first.
		announced = "https://" + announced
	}

	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()
	// Print the listener's own address, not the flags. With --port 0, or a host
	// with no port, the flags would print an address the user cannot connect
	// to.
	fmt.Fprintf(stderr, "liar: listening on %s\n", announced)

	// The shutdown context does not inherit ctx's cancellation. On Ctrl-C, ctx
	// is already done, so the drain would get no time at all. liar cuts a
	// response that is waiting out a delay first, because the drain would
	// otherwise wait for it and give up.
	shutdown := func() error {
		srv.EndWaits()
		unused.closeAll()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		fmt.Fprintln(stderr, "\nliar: shutting down")
		return shutdown()
	case err := <-srv.ConfigErrors():
		// --strict: the verbatim error is already on its way to the client and
		// on stderr. Shutdown drains that request instead of cutting it, so the
		// client still reads the whole thing. The trace was already printed
		// once, so main prints only why the server stopped.
		_ = shutdown()
		return strictEnd(err)
	case err := <-stop:
		shutdownErr := shutdown()
		if err != nil {
			return err
		}
		return shutdownErr
	}
}

// strictEnd returns the error that ends a run which --strict stopped after it served err. The
// kind of err picks the exit code, so a CI job can tell whose fault it was from the code alone.
func strictEnd(err error) error {
	if eval.Rejected(err) {
		return &rejectedError{}
	}
	if _, ok := errors.AsType[*eval.InternalError](err); ok {
		// A plain error, so report exits 1. Exit 3 would say the user's file is wrong, of a
		// failure the response itself calls a bug in liar.
		return errStrictInternalError
	}
	return givenWrong(errStrictConfigError)
}

// errStrictConfigError ends serve after --strict served a config error. Its
// text is deliberately short. report prints it as "liar serve: …", and the
// Jsonnet trace it stands in for was already written to stderr verbatim.
var errStrictConfigError = errors.New("a config error was served under --strict; shutting down")

// errStrictInternalError ends serve after --strict served an internal error. Its detail was
// already written to stderr, as reportConfigError prints it.
var errStrictInternalError = errors.New("an internal error in liar was served under --strict; shutting down")

// rejectedError ends serve after --strict served a rejection: a route called
// http.reject, because the client sent what it does not accept. report exits 5
// for it, so a CI job tells "the component sent the wrong thing" from "the mock
// is broken" (3) by the code alone. Exit 3 was rejected: it would say "fix your
// input" of a liar file that has nothing to fix.
type rejectedError struct{}

func (*rejectedError) Error() string {
	return "a route rejected a request under --strict; shutting down"
}
