package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
	"github.com/ph-s/liar/internal/router"
	"github.com/ph-s/liar/internal/store"
	"github.com/ph-s/liar/internal/watch"
)

// Options configures a Server.
type Options struct {
	// Eval is passed straight to eval.New. It holds the router path, the
	// library path and the external variables.
	Eval eval.Options
	// VMs is the size of the VM pool, which is the number of requests
	// evaluated in parallel. Zero means GOMAXPROCS. One means a single VM that
	// serves requests one at a time.
	VMs int
	// Log is how much of the request traffic reaches ErrOut. The zero value
	// writes one line per request. Config errors and warnings reach ErrOut at
	// every level.
	Log LogLevel
	// ErrOut receives the request log and config errors. Zero means stderr.
	ErrOut io.Writer
	// MaxBody is the largest request body, in bytes, that the server accepts.
	// A larger body gets a 413. Zero means no limit.
	MaxBody int64
	// Timeout is the longest one route evaluation may take. If it expires, the
	// request gets a 504 and the evaluation is stopped through eval.VM's
	// interrupt hook. Zero means no limit. It does not bound the wait for a
	// free VM, because the pool is meant to hold requests back.
	Timeout time.Duration
	// CORS makes the server answer preflight requests and add
	// Access-Control-Allow-Origin to every response. A browser app on another
	// origin needs both to call the mock. It is off by default. It answers
	// only an origin on loopback unless CORSAny is set, and never a request
	// under router.ReservedPrefix.
	CORS bool
	// CORSAny makes CORS answer every origin, not only one on loopback.
	CORSAny bool
	// Strict makes a config error terminal, and a rejection too. The error is
	// still served verbatim and marked Liar: config-error or Liar: rejected,
	// but the first one is also sent on ConfigErrors so the caller can shut
	// down. It is off by default. It covers
	// a route that fails only when a request forces it, such as a lazily bound
	// --var-file, which a failed startup load cannot see.
	Strict bool
	// Reload turns on hot reload. The server checks the router file and its
	// transitive import tree for changes, and an edit rebuilds the VM pool so
	// the next request sees it. It is off by default: a router that loaded
	// then stays frozen.
	Reload bool
	// WatchInterval is the shortest time between two checks of the files a
	// load depends on. A request that arrives inside the interval is answered
	// by the generation the last check left. Zero means a check on every
	// request.
	WatchInterval time.Duration
	// Tap, when set, records every request for the log tool of `liar mcp`.
	// The tool holds the same *Tap to read the records. The zero value records
	// nothing, and without -v no Capture is allocated. `liar serve` leaves it
	// nil.
	Tap *Tap

	// Send is where a route's `send` may reach. The zero value allows loopback
	// only.
	Send SendPolicy
	// Proxy chooses the proxy for each request that liar makes itself, which
	// is a proxy route's request or a send's. It works as http.Transport's
	// Proxy does. Zero means http.ProxyFromEnvironment, which reads
	// HTTP_PROXY, HTTPS_PROXY and NO_PROXY. It is a function, not those
	// variables read here, because Go reads them once per process. A test can
	// then set its own proxy without changing the environment of other tests.
	Proxy func(*http.Request) (*url.URL, error)

	// LoadErrorPrefix, when set, is written before liar's own load error, such
	// as two patterns that tie. `liar routes` and --strict write the command's
	// name in the same place, so the error reads the same on every path. A
	// Jsonnet error never gets the prefix, because it is passed through
	// verbatim.
	LoadErrorPrefix string
}

// LogLevel is how much of the request traffic a Server writes to ErrOut.
type LogLevel int

const (
	// LogSummary writes one line per request. It is the zero value.
	LogSummary LogLevel = iota
	// LogQuiet writes no request lines and no notice of a reload (-q).
	LogQuiet
	// LogVerbose writes each request's headers, bodies and captured std.trace
	// output as one block (-v). It also logs why only the files the router
	// names are watched, when its import tree cannot be resolved.
	LogVerbose
)

// DefaultWatchInterval is the WatchInterval that `liar serve` and `liar mcp`
// use. It is shorter than the time someone takes to save a file and send the
// request that should see the edit, by hand or through an agent's tool calls.
// So the next request after a save sees the edit. It also limits the stat
// passes to a hundred a second, however many requests arrive. A pass on every
// request would cost each request one syscall per file in the import tree.
const DefaultWatchInterval = 10 * time.Millisecond

// Server serves a router file over HTTP.
//
// It loads the route table once, at construction. If that fails, the server
// still serves. Every request gets the verbatim Jsonnet error as a 500. The
// server tries the load again when a file it depends on changes, so fixing the
// file makes the next request work without a restart.
//
// Each load makes a new generation. The router code and the data it seeds the
// store with belong together. A request that resolved one generation and finds
// another when it reads the data starts over (see staleGeneration).
//
// If Options.Reload is off (the zero value), a router that loaded is never
// reloaded. go-jsonnet caches file contents per VM, so the pool keeps the
// snapshot it started with until the process restarts. If Reload is on, the
// server stats the dependency tree on every request, or at most once per
// Options.WatchInterval. An edit rebuilds the whole pool. Requests in flight
// finish against the old pool, which is then collected.
type Server struct {
	opts   Options
	errOut io.Writer
	// logMu serializes writes to errOut. Concurrent requests log and report
	// config errors independently. An arbitrary io.Writer, such as a
	// bytes.Buffer in a test, may not be safe for concurrent Write calls. The
	// syscalls behind os.Stderr are.
	logMu sync.Mutex

	timeout time.Duration

	// tap is Options.Tap. It is nil when recording is off, so every site that
	// writes to it checks for nil.
	tap *Tap

	// store holds the data clients have written. It belongs to the Server and
	// not to the pool, because a reload replaces the pool and must not take the
	// data with it.
	store *store.Store
	// counters holds the values of req.count. It is reset with the store.
	counters counters
	// optimisticTries is defaultOptimisticTries. It is a field so a test can
	// force the locked path without arranging a real pile-up.
	optimisticTries int

	// lastStat is the time, in Unix nanoseconds, when the last stat pass over
	// a generation's dependencies began. WatchInterval uses it.
	lastStat atomic.Int64
	// stat is (*watch.Set).Changed. It is a field so a test can count the
	// passes.
	stat func(*watch.Set) bool

	// configErrors carries the first config error or rejection served under
	// Options.Strict.
	// Its buffer holds one error. Only the run loop receives from it, and it
	// is never closed.
	configErrors chan error

	// gen is the generation that requests resolve their route against. It is
	// the last load, whether or not the load failed. live is the last
	// generation that loaded, whose data the store holds. publish stores live
	// before it seeds the store, and gen after.
	gen  atomic.Pointer[generation]
	live atomic.Pointer[generation]

	// handler is the request pipeline, wrapped in the middleware that the
	// options turn on.
	handler http.Handler

	// reloading is held by the one request that builds the next generation.
	// Other requests never wait for it. A request that sees an edit while
	// another request is building continues with the current generation (see
	// reload).
	reloading sync.Mutex

	// waitsEnded is closed by EndWaits.
	waitsEnded   chan struct{}
	endWaitsOnce sync.Once

	// upstream carries every request that a proxy route forwards.
	upstream http.RoundTripper

	// sendClient carries every request that a route's `send` makes. sendCtx
	// bounds all of them and ends with EndWaits. sending counts the goroutines
	// still working through a response's list, so a test can wait for them.
	sendClient *http.Client
	sendCtx    context.Context
	endSends   context.CancelFunc
	sending    sync.WaitGroup
}

// generation is what one load produces. It is never changed after it is
// published. The router code (the table and the pool) and the data it seeds the
// store with belong together. A request must run one generation's code against
// that generation's data. A load that failed is also a generation. It holds the
// error and the files to watch to know when to try again. So a request reads
// one pointer, whichever kind it finds.
type generation struct {
	table *router.Table
	pool  *eval.Pool
	deps  *watch.Set
	err   error

	// replaced is closed when the generation after this one becomes the one
	// that requests resolve.
	replaced chan struct{}

	// onError is true if the router declares onError::. A router without it
	// answers a client's mistake without taking a VM.
	onError bool

	// staticProxies caches, by "METHOD pattern", whether a route is a static
	// proxy (see streams). Only this generation's code can say. It is the one
	// field of a generation that is filled in after the generation is
	// published.
	staticProxies sync.Map
}

// New builds a Server and attempts the initial load. It does not return a load
// failure as an error, because by default the server serves 500s and tries
// again. A caller that wants to fail fast checks LoadError.
func New(opts Options) *Server {
	if opts.VMs < 1 {
		opts.VMs = runtime.GOMAXPROCS(0)
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = os.Stderr
	}

	s := &Server{
		opts:         opts,
		errOut:       errOut,
		configErrors: make(chan error, 1),
		waitsEnded:   make(chan struct{}),
		timeout:      opts.Timeout,
		store:        store.New(),
		tap:          opts.Tap,

		optimisticTries: defaultOptimisticTries,
		stat:            (*watch.Set).Changed,
	}
	s.sendClient = newSendClient(s.outboundProxy)
	s.upstream = newUpstreamTransport(s.outboundProxy)
	// This is not a request's context. What a route sends outlives the
	// request, and only a shutdown ends it.
	s.sendCtx, s.endSends = context.WithCancel(context.Background())
	h := http.Handler(http.HandlerFunc(s.handle))
	if opts.CORS {
		h = s.cors(h)
	}
	s.handler = s.observe(h)
	g, initial := s.load()
	// With --strict, the caller returns the error and prints it.
	if g.err != nil && !opts.Strict {
		s.reportLoadError(g.err)
	}
	s.publish(nil, g, initial)
	return s
}

// ConfigErrors returns a channel that delivers the first config error or
// rejection served while Options.Strict is on. eval.Rejected tells which. The run loop uses it to shut the server down with
// a nonzero exit. The channel never delivers if Strict is off. The server
// serves errors verbatim either way. The channel only signals the caller.
func (s *Server) ConfigErrors() <-chan error { return s.configErrors }

// EndWaits ends every wait that a response is in, such as an envelope's delay
// or a stream's chunk delay. It also ends every later wait as it starts. It
// closes each such connection and writes nothing more to it. A request that a
// route's send has not yet made is dropped, and one under way is stopped.
//
// The caller is shutting down. A request's context does not end when
// http.Server.Shutdown begins, so a wait would hold the drain for as long as
// the wait has left. For a chunk that is up to maxDelay.
//
// EndWaits closes the connection because the alternative is to let the handler
// return, and then net/http finishes the response. That would send an empty 200
// for a route still in its delay, or end a stream as if it were whole. Neither
// is what the route declared, and a test would read it as the mock's answer.
func (s *Server) EndWaits() {
	s.endWaitsOnce.Do(func() {
		close(s.waitsEnded)
		s.endSends()
	})
}

// WaitSends waits until every request that a route's send has asked for so far
// is made or has failed, and the tap holds it. `liar test` reads the tap to tell
// that a callback was sent.
func (s *Server) WaitSends() { s.sending.Wait() }

// wait waits d before r's response goes on. It returns false if the client went
// away or EndWaits was called, and then the caller must write nothing more.
// Otherwise it returns true.
func (s *Server) wait(w http.ResponseWriter, r *http.Request, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.Context().Done():
		return false
	case <-s.waitsEnded:
		// A write deadline that has already passed makes fail the writes that
		// net/http does when the handler returns: the implicit 200 and the
		// chunk that ends a body. net/http closes the connection when they
		// fail. Aborting with panic(http.ErrAbortHandler) has the same
		// effect, but no request path panics, so it is not used. A writer
		// with no deadline to set, such as a test's recorder, has no
		// connection to close either.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Unix(1, 0))
		return false
	}
}

// LoadError returns the reason the router file could not be loaded, or nil if
// it loaded.
func (s *Server) LoadError() error {
	return s.gen.Load().err
}

// reportLoadError prints the error of a failed load to ErrOut, once, when the
// load fails. The requests that the failed generation answers repeat the error
// to their clients, not to the terminal. It prints under -q as well, as any
// config error does.
func (s *Server) reportLoadError(err error) {
	msg := eval.WithHint(err)
	if evalErr := (*eval.Error)(nil); !errors.As(err, &evalErr) {
		msg = s.opts.LoadErrorPrefix + msg
	}
	s.logError(msg)
}

// RouteTable returns the current route table, ordered by specificity. It is
// the same table that `liar routes` prints, warnings included. It is reused so
// that the routes tool of `liar mcp` cannot drift from it. Like current, it
// retries a broken router and picks up a hot reload before it reads the table.
func (s *Server) RouteTable() (*router.Table, error) {
	g := s.current()
	if g.err != nil {
		return nil, g.err
	}
	return g.table, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// handle is the request pipeline proper. The observe and cors wrappers wrap it.
// Suppose a reload replaces the generation that a request resolved its route
// against, and the request finds out when it would read the data. Then the
// request starts over against the current generation. Nothing has been written
// to the client by then, and the body that the request already read is still in
// r.Body.
func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if reserved(r) {
		// This happens before any generation is resolved. The data belongs to
		// the server, so the server answers whether or not the router loads.
		s.serveReserved(w, r)
		return
	}
	var ticket countTicket
	for {
		stale := s.serveOnce(w, r, &ticket)
		if stale == nil {
			return
		}
		// The generation that replaces it may still be seeding the store.
		// Resolving the stale one again would only find it stale again.
		select {
		case <-stale.replaced:
		case <-r.Context().Done():
			return // the client went away, so nothing is written
		}
	}
}

// routeCall is the route that a request resolved to, with the request that the
// route is called with. The stages after match pass it along, so every stage
// names the route the same way.
type routeCall struct {
	// pattern is the route's pattern as the router file spells it.
	pattern string
	// method is the method of the handler that runs. It differs from the
	// request's method for a synthesised HEAD. That runs the GET handler while
	// req.method still reports HEAD, so a route can branch on it honestly.
	method string
	// name is "METHOD pattern". An error uses it to name the route.
	name string
	req  eval.Request
	// stream is true for a static proxy route. Its body goes to the upstream as
	// it arrives, instead of being read first (see streams).
	stream bool
}

// serveOnce makes one attempt to serve r against the generation that current
// returns. It has four stages: match, decode, execute and respond. Each stage
// either returns what the next stage needs or answers r itself. It returns the
// generation only if a reload replaced it before the route ran. In every other
// case, including errors, the response has been written.
func (s *Server) serveOnce(w http.ResponseWriter, r *http.Request, ticket *countTicket) (stale *generation) {
	g := s.current() //nolint:contextcheck // a reload is shared, so no request's context bounds it (see loader.checks)
	call := s.match(w, r, g)
	if call == nil {
		return nil
	}
	call.stream = s.streams(r.Context(), g, call)
	if err := s.decode(r, call, ticket); err != nil {
		s.failIn(w, r, g, call.pattern, err)
		return nil
	}
	env, body, err := s.execute(r.Context(), g, call)
	switch {
	case errors.Is(err, errStaleGeneration):
		return g
	case err != nil:
		if call.stream {
			// Nothing forwarded the body, so read it as for any body that
			// liar answers itself. -v and the tap need it.
			s.readUnroutedBody(r)
		}
		s.failIn(w, r, g, call.pattern, err)
	default:
		s.respond(w, r, call, env, body)
	}
	return nil
}

// match resolves r to the route of g that answers it. Sometimes there is no
// route to run: g did not load, no pattern matches, the pattern does not serve
// the method, or r is a CORS preflight. Then match answers r itself and returns
// nil.
func (s *Server) match(w http.ResponseWriter, r *http.Request, g *generation) *routeCall {
	if g.err != nil {
		s.readUnroutedBody(r)
		// The trace was printed once, when the load failed (see
		// reportLoadError). Otherwise every request that g answers would
		// print it again.
		s.respondError(w, r, "", g.err)
		s.signalStrict(g.err)
		return nil
	}

	// Use EscapedPath, not Path. Matching splits the path before it decodes
	// it, so an encoded slash stays inside one segment.
	route, params, ok := g.table.Lookup(r.URL.EscapedPath())
	if !ok {
		s.readUnroutedBody(r)
		s.answer(w, r, g, "", &notFoundError{method: r.Method, path: r.URL.Path, nearest: g.table.Nearest(r.URL.EscapedPath(), nearestLimit)})
		return nil
	}
	pattern := route.Pattern.Raw
	if c := captureOf(r.Context()); c != nil {
		// Record this even for the 405 below. The pattern did match and only
		// the method did not. -v and the tap then say so, and do not report
		// "no route matched" for a case that plainly matched.
		c.MatchedPattern = pattern
		c.MatchedParams = params
	}
	// This must come before the method check. Otherwise a preflight for a
	// route that declares only GET gets a 405, and the browser never sends the
	// real request. It applies only when CORS answers the request's origin.
	// Otherwise an OPTIONS request is still the router file's own business.
	if s.answersCORS(r) && isPreflight(r) {
		s.readUnroutedBody(r)
		writePreflight(w, r, route.Methods)
		return nil
	}

	method, ok := handlerMethod(r.Method, route.Methods)
	if !ok {
		s.readUnroutedBody(r)
		allowed := servableMethods(route.Methods)
		slices.Sort(allowed)
		s.answer(w, r, g, pattern, &methodNotAllowedError{method: r.Method, pattern: pattern, allowed: allowed})
		return nil
	}
	return &routeCall{
		pattern: pattern,
		method:  method,
		name:    method + " " + pattern,
		req:     eval.Request{Route: pattern, Path: params},
	}
}

// streams reports whether call's route is a static proxy. A static proxy is an
// object with a proxy field, not a function. Such a route cannot look at the
// body, so the server does not read the body before it forwards it. None of the
// costs of reading apply: the size limit and the UTF-8 and JSON checks. A
// dynamic route that forwards learns whether to forward only after it receives
// the body. So the server reads the body first, as for any route.
//
// Only the generation's code can answer this. The server asks once per route
// and keeps the answer. If the code cannot even tell the route's handler apart,
// the server reads the body first, like any other route. The error is answered
// when the route runs.
func (s *Server) streams(ctx context.Context, g *generation, call *routeCall) bool {
	if known, ok := g.staticProxies.Load(call.name); ok {
		streaming, _ := known.(bool) // only this function stores here, and it stores a bool
		return streaming
	}
	vm, err := g.pool.Get(ctx)
	if err != nil {
		return false
	}
	evalCtx, cancel := eval.WithTimeout(ctx, s.timeout)
	static, err := vm.StaticProxy(evalCtx, call.pattern, call.method)
	cancel()
	g.pool.Put(vm)
	if err != nil {
		return false
	}
	g.staticProxies.Store(call.name, static)
	return static
}

// decode completes call's request from r, and counts it.
func (s *Server) decode(r *http.Request, call *routeCall, ticket *countTicket) error {
	if err := s.buildRequest(r, &call.req, !call.stream); err != nil {
		return err
	}
	// Count the request only now, when the route will see it. A request that
	// got a 400 or 413 never reached the route, so it must not take a number
	// that the route would then skip. The ticket stops a request that starts
	// over on a new generation from taking a second number.
	call.req.Count = s.counters.next(ticket, call.pattern, r.Method)
	return nil
}

// execute runs call against g's code and the data, and commits what the route
// writes (see transact). It returns errStaleGeneration if g no longer holds the
// data.
func (s *Server) execute(ctx context.Context, g *generation, call *routeCall) (*envelope, []byte, error) {
	return s.transact(call.name, func(snap *store.Snapshot) (*envelope, []byte, error) {
		// Check this after snap was taken. That order makes the code and the
		// data consistent. See staleGeneration.
		if s.staleGeneration(g) {
			return nil, nil, errStaleGeneration
		}
		return s.run(ctx, g.pool, snap, call)
	})
}

// respond writes the route's answer. For a proxy route it writes the
// upstream's answer. Otherwise it writes the envelope's answer once the
// envelope's delay is over.
func (s *Server) respond(w http.ResponseWriter, r *http.Request, call *routeCall, env *envelope, body []byte) {
	if env.Proxy != nil {
		s.proxy(w, r, call.name, env.Proxy, call.stream)
		return
	}

	// The delay waits here, after the envelope is fully validated and
	// rendered and the VM is back in the pool (see the defer in evaluate). So
	// the delay never holds up either one. If the client goes away during the
	// wait, nothing is written. The status stays 0, and the log line already
	// reports that.
	if !s.wait(w, r, env.Delay) {
		return
	}

	header := w.Header()
	for k, values := range env.Headers {
		for _, v := range values {
			header.Add(k, v)
		}
	}
	if env.Stream != nil {
		if s.writeStream(w, r, env) {
			queueSends(w, call.name, env.Send)
		}
		return
	}
	if len(env.Send) > 0 && !bodiless(env.Status) {
		// Declare the length, so the flush below cannot make the body
		// chunked.
		header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	w.WriteHeader(env.Status)
	if len(body) > 0 {
		_, _ = w.Write(body) //nolint:gosec // a mock serves the body its route chose, whatever its type, because that is the product
	}
	if len(env.Send) > 0 {
		// Put the answer on the wire before the first request is sent. Then a
		// client never gets the callback before the answer that announced it.
		_ = http.NewResponseController(w).Flush()
		queueSends(w, call.name, env.Send)
	}
}

// staleGeneration reports whether g no longer holds the store's data. g is the
// generation that a request resolved its route against. A request calls it
// after it takes its snapshot of the data. The order matters: see publish.
func (s *Server) staleGeneration(g *generation) bool {
	return s.live.Load() != g
}

// defaultOptimisticTries is the number of times the server evaluates a request
// that writes against the live data and tries to commit, without holding any
// lock. After that many failures, the request takes the store's commit lock
// for one evaluation that cannot lose. Only contention needs the locked path,
// because a lone client never conflicts.
const defaultOptimisticTries = 3

// run resolves call against snap to a fully validated and rendered response.
// It takes no action. It writes nothing to the client and commits nothing, so
// the caller can run it again. vms is the pool of the generation that call
// was resolved against. The VM is back in the pool when run returns.
func (s *Server) run(ctx context.Context, vms *eval.Pool, snap *store.Snapshot, call *routeCall) (*envelope, []byte, error) {
	vm, err := vms.Get(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, errClientGone
		}
		return nil, nil, err
	}
	// evaluate owns the return of the VM. It always puts the VM back before it
	// returns, whether or not a timeout happened.
	raw, err := s.evaluate(ctx, vms, vm, snap, call)
	if err != nil {
		return nil, nil, err
	}
	env, err := decodeEnvelope(call.name, raw)
	if err != nil {
		return nil, nil, err
	}
	if env.Proxy != nil {
		return env, nil, nil
	}
	body, err := s.render("route "+call.name, env)
	if err != nil {
		return nil, nil, err
	}
	if err := s.renderSend(call.name, env); err != nil {
		return nil, nil, err
	}
	return env, body, nil
}

// transact runs a route and commits what the route asked to write, as one step.
// The writes are applied to the same data that the route read. If that data
// changed, the route runs again.
//
// Running a route twice is safe. A route is a pure function of its request and
// the snapshot. A write happens only here, after the whole response has
// validated. A response that fails to validate commits nothing.
//
// A request that does not write runs once, at the snapshot it was given, and is
// serializable there. A request that writes is serializable at the version
// where its commit lands. The store refuses the commit unless that is still the
// version the request read. If all its optimistic tries lose, the request takes
// the store's commit lock before it reads, so it cannot lose again. The lock
// holds off other commits only. It never holds off readers or VMs. No VM
// holder ever waits on it. So the wait for a VM inside the lock is bounded by
// --timeout and cannot deadlock.
func (s *Server) transact(name string, run func(*store.Snapshot) (*envelope, []byte, error)) (*envelope, []byte, error) {
	for range s.optimisticTries {
		snap := s.store.Current()
		env, body, err := run(snap)
		if err != nil || len(env.Writes) == 0 {
			return env, body, err
		}
		switch err := s.store.Commit(snap, env.Writes); {
		case err == nil:
			return env, body, nil
		case errors.Is(err, store.ErrConflict):
			continue
		default:
			return nil, nil, fmt.Errorf("route %s: %w", name, err)
		}
	}

	var env *envelope
	var body []byte
	var runErr error
	err := s.store.Exclusive(func(cur *store.Snapshot) (store.Writes, error) {
		env, body, runErr = run(cur)
		if runErr != nil {
			return nil, runErr
		}
		return env.Writes, nil
	})
	switch {
	case runErr != nil:
		// This is the route's own error, unchanged. The Jsonnet message is
		// passed on verbatim and never prefixed.
		return nil, nil, runErr
	case err != nil:
		return nil, nil, fmt.Errorf("route %s: %w", name, err)
	}
	return env, body, nil
}

// current returns the generation that a request should run against. It reloads
// when a file that the current load depends on has changed. A broken router is
// retried only when something it was loaded from changed, or, if the server
// could not tell which files those were, something it could have been loaded
// from. A router that loaded is reloaded only when Reload is on.
func (s *Server) current() *generation {
	g := s.gen.Load()
	switch {
	case g.err != nil:
		// Do not retry unconditionally. The same bytes would fail the same way,
		// and each retry prints the trace again. This does not depend on
		// Reload. Reload freezes a router that loaded, not one that did not.
		if s.depsChanged(g) {
			return s.reload(g)
		}
		return g
	case s.opts.Reload && s.depsChanged(g):
		return s.reload(g)
	default:
		return g
	}
}

// depsChanged reports whether a file that g was loaded from has changed. It
// stats the files at most once per WatchInterval across all requests. A request
// that arrives inside the interval gets false. So does a request that arrives
// while another request holds the pass for this interval.
func (s *Server) depsChanged(g *generation) bool {
	if every := s.opts.WatchInterval; every > 0 {
		now := time.Now().UnixNano()
		last := s.lastStat.Load()
		if now-last < int64(every) || !s.lastStat.CompareAndSwap(last, now) {
			return false
		}
	}
	return s.stat(g.deps)
}

// reload builds and publishes the generation that follows seen, and returns the
// generation to run against. seen is the generation that the caller found out
// of date. Only one request builds at a time, and no other request waits for
// it. A request that sees the edit while another is building runs against seen,
// or answers with seen's error, as it would have a moment before the edit. The
// builder checks seen again when it holds the lock, so two requests that race
// on one edit reload once.
//
// If a reload fails to load, it publishes the error and the watch set of the
// failed load. The server serves the verbatim error, exactly as at startup.
func (s *Server) reload(seen *generation) *generation {
	if !s.reloading.TryLock() {
		return seen
	}
	defer s.reloading.Unlock()
	if cur := s.gen.Load(); cur != seen || !s.stat(cur.deps) {
		return cur // another request already reloaded
	}

	next, initial := s.load()
	if next.err != nil {
		s.reportLoadError(next.err)
	}
	s.publish(seen, next, initial)
	return next
}

// publish makes next the generation that requests resolve. next was built after
// prev, which is nil at startup. If next loaded, publish seeds the store from
// initial.
//
// The order of the steps keeps a request's code and data together without a
// lock on the request path. publish stores live first, then seeds the store,
// then stores gen. So a generation is live before its data exists, and
// requests can resolve it only after the data exists:
//   - A request that holds an older generation takes its snapshot after the
//     seeding has begun. It finds that live has moved past its generation
//     (see staleGeneration), and it starts over.
//   - A request resolves next only after the seeding. So every snapshot it
//     takes holds next's data, or the data of a later generation. A later
//     generation has moved live on first.
//
// A request that found itself stale before gen moves on waits for prev's
// replaced channel. It does not resolve prev again. A load that failed leaves
// live and the data alone. A request that resolved the last generation that
// loaded may still finish against it, with its code and data together.
//
// publish is called only when nothing can fail, so an abandoned load has not
// reset the data. Only New, or the one request that holds s.reloading, calls it.
func (s *Server) publish(prev, next *generation, initial *loader.Mock) {
	if next.err == nil {
		s.live.Store(next)
		if s.store.Seed(initial.Initial, initial.InitialErr) {
			s.counters.reset()
			s.logNotice(fmt.Sprintf("the initial store in %s changed, so what was written and req.count are reset", s.opts.Eval.RouterPath))
		}
		// Log this before gen moves. Then no request's line in the log comes
		// before the reload that the request ran against. A router that comes
		// back from a failed load logs nothing, because the error that it stops
		// answering with is enough.
		if prev != nil && prev.err == nil {
			s.logNotice("reloaded " + s.opts.Eval.RouterPath)
		}
	}
	s.gen.Store(next)
	if prev != nil {
		close(prev.replaced)
	}
}

// load builds the next generation and prints what the load warns about. It also
// returns the load itself. publish seeds the data with its initial store.
func (s *Server) load() (*generation, *loader.Mock) {
	m, err := loader.Load(loader.Options{Eval: s.opts.Eval, VMs: s.opts.VMs, Timeout: s.opts.Timeout})
	if m.Table != nil {
		s.warn(m.Table)
	}
	g := &generation{deps: m.Deps, err: err, replaced: make(chan struct{})}
	if err == nil {
		g.table, g.pool, g.onError = m.Table, m.Pool, m.OnError
	}
	return g, m
}
