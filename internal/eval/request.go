package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Request is the argument that a dynamic route handler receives. It is a
// function parameter, not a TLA or an ExtVar. A top-level argument would make
// the router file itself a function of the request. RouteTable could then not
// be extracted once at load time without a request in hand.
//
// Query and Headers hold the first value of each name. This lets a route
// write req.query.limit without handling lists. QueryAll and HeadersAll keep
// every value. Header keys are in canonical MIME form, such as "Content-Type".
//
// The JSON tags are the field names that the router file sees. This struct is
// therefore the definition of the request object, and no hand-kept Go mirror
// of it exists.
type Request struct {
	Method string `json:"method"`
	// Host is the name the client used to reach the mock. It is lowercase and
	// has no port, so one router can answer for several hosts. The port is
	// dropped because a client on port 443 sends none and a client on a dev
	// port does, and a route that matches on the name should match both.
	Host string `json:"host"`
	// Authority is the Host header as the client sent it, in lowercase. It
	// keeps the port and the brackets of an IPv6 address, as in
	// localhost:8080 or [::1]:8080. An absolute link back to a mock on its own
	// port needs it: Scheme + "://" + Authority + a path. Host would drop the
	// port.
	Authority string `json:"authority"`
	// Scheme and Target, with Authority, are what an absolute link back to
	// the mock needs. Target is the path and query as the client sent them,
	// still escaped, so it can go into a Location header unchanged. Path holds
	// the captured params instead.
	Scheme string `json:"scheme"`
	Target string `json:"target"`
	// Route is the pattern that matched, spelled as in the router file. A
	// helper mounted under several patterns uses it to tell which one is
	// serving.
	Route      string              `json:"route"`
	Path       map[string]string   `json:"path"`
	Query      map[string]string   `json:"query"`
	QueryAll   map[string][]string `json:"queryAll"`
	Headers    map[string]string   `json:"headers"`
	HeadersAll map[string][]string `json:"headersAll"`
	// Cookies holds the first value of each name, like Headers. There is no
	// CookiesAll. A repeated name is rare, and the Cookie entry of HeadersAll
	// already keeps every value.
	Cookies map[string]string `json:"cookies"`
	Body    any               `json:"body"`
	Count   Count             `json:"count"`
}

// Count gives the position of a request among those that reached a route.
// Each count starts at 1. A route can then answer "every third call fails"
// without a counter of its own. This makes a route depend on how many requests
// came before as well as on the request itself. The numbers start again when
// the store does.
type Count struct {
	Server uint64 `json:"server"`
	Route  uint64 `json:"route"`
	Method uint64 `json:"method"`
}

// withEmptyMaps returns r with each nil map replaced by an empty one. A route
// body can then write `'x' in req.query` without first checking that req.query
// is not null.
func (r Request) withEmptyMaps() Request {
	if r.Path == nil {
		r.Path = map[string]string{}
	}
	if r.Query == nil {
		r.Query = map[string]string{}
	}
	if r.QueryAll == nil {
		r.QueryAll = map[string][]string{}
	}
	if r.Headers == nil {
		r.Headers = map[string]string{}
	}
	if r.HeadersAll == nil {
		r.HeadersAll = map[string][]string{}
	}
	if r.Cookies == nil {
		r.Cookies = map[string]string{}
	}
	return r
}

type evaluateResult struct {
	HandlerType string          `json:"handlerType"`
	Result      json.RawMessage `json:"result"`
}

// Call is one route evaluation and everything that belongs to it alone: the
// route, the request, the data it reads and where its trace goes. Passing them
// together keeps one request's data and trace away from the next request that
// the same pooled VM serves.
type Call struct {
	// Pattern and Method name the handler, which is router[Pattern][Method].
	Pattern string
	Method  string
	Req     Request
	// Store is the written data that the route reads, as req.store and through
	// the store natives. It is nil outside serving, and reading it is then an
	// error.
	Store StoreReader
	// Trace receives the route's std.trace output. If nil, the output goes to
	// stderr.
	Trace io.Writer
}

// callState is the part of the evaluation in progress that the store natives
// read.
type callState struct {
	// req is the request as requestNative hands it over.
	req   map[string]any
	store StoreReader
	// storeErrHit is set when a native answered with store.Err(). It lets
	// EvaluateRoute return that error itself and not Jsonnet's wrapping of its
	// text.
	storeErrHit bool
	// rejected is set when the route called http.reject. Jsonnet cannot catch
	// an error, so once it is set, the evaluation ends with that call's error.
	rejected bool
	// readStore and readClock are set when a native read the written data, or
	// a clock that moves (--clock real), during this evaluation.
	readStore, readClock bool
}

// staticRead returns what a static route read that changes between requests:
// "the written data", "the clock", or "" if it read neither.
func (c callState) staticRead() string {
	switch {
	case c.readStore:
		return "the written data"
	case c.readClock:
		return "the clock, which --clock real moves"
	}
	return ""
}

// staticReadError returns the error for a static route that read something
// that changes. go-jsonnet keeps an object's field values for the life of the
// VM. Such a route would give the first value it read to every later request
// on the same VM. That answer is stale, and nothing says so. The alternative
// was to evaluate every static route on each request. It was rejected because
// it removes the memoizing that a large static body relies on, from every
// route, to rescue one that is better written as the function it already
// behaves as.
func staticReadError(c Call, read string) error {
	return fmt.Errorf("route %s %s is a value: liar builds it once per evaluator and keeps it, but it reads %s, which changes between requests; to evaluate it on every request, write it as a function, %s(req)",
		c.Method, c.Pattern, read, c.Method)
}

// EvaluateRoute evaluates router[c.Pattern][c.Method]. If the value is a
// function, EvaluateRoute calls it with c.Req. Otherwise it serves the value
// as it is. A function is the only mark of a dynamic route. There is no
// keyword, annotation or helper, so both kinds are written the same way.
//
// The value must be a function or an object. This is checked here, at
// evaluation, and not at load. A check at load would force every handler and
// break the laziness that RouteTable guarantees.
//
// Callers are expected to resolve the pattern and method against a loaded
// router.Table first (router.Table.Lookup and Route.Methods). EvaluateRoute does not
// tell a missing pattern or method apart from any other Jsonnet evaluation
// error. The server answers 404 and 405.
//
// ctx bounds the evaluation. A context.Background() never interrupts it. A
// context from context.WithTimeout stops it after the deadline and
// EvaluateRoute returns the context's own error. The caller must treat that
// as a timeout and not as the route's own output.
func (v *VM) EvaluateRoute(ctx context.Context, c Call) (json.RawMessage, error) {
	key := c.Method + " " + c.Pattern
	if read, ok := v.staticReads[key]; ok {
		return nil, staticReadError(c, read)
	}
	v.cur = callState{store: c.Store}
	defer func() { v.cur = callState{} }()
	if c.Trace != nil {
		v.vm.SetTraceOut(c.Trace)
		defer v.vm.SetTraceOut(os.Stderr)
	}

	// The request reaches the snippet through requestNative and is not
	// spliced into it as Jsonnet source. go-jsonnet takes the result of a
	// native as values, with nothing to lex or parse. Parsing is what a large
	// body would otherwise cost (BenchmarkEvaluateRoute).
	req, err := requestValue(c.Req)
	if err != nil {
		return nil, &InternalError{Err: fmt.Errorf("encoding request: %w", err)}
	}
	v.cur.req = req

	snippet := fmt.Sprintf(`
local router = import %s;
local request = std.native(%s)() + { store:: %s };
local handler = router[%s][%s];
{
  handlerType: std.type(handler),
  result: if std.type(handler) == 'function' then handler(request) else handler,
}
`, jsonString(v.path), jsonString(requestNativeName), storeExpr(c.Store), jsonString(c.Pattern), jsonString(c.Method))

	var result evaluateResult
	if err := v.evalSnippet(ctx, "<liar:eval>", snippet, "route result", &result); err != nil {
		if v.cur.storeErrHit {
			if _, ok := errors.AsType[*Error](err); ok {
				// Return the initial store's own error verbatim. What Jsonnet
				// reported here is that text wrapped in this snippet's trace.
				return nil, c.Store.Err()
			}
		}
		if e, ok := errors.AsType[*Error](err); ok && v.cur.rejected {
			// A hint is about a mistake in the file, and this is none.
			return nil, &Error{Msg: e.Msg, Rejected: true}
		}
		return nil, err
	}
	if result.HandlerType != "function" && result.HandlerType != "object" {
		return nil, fmt.Errorf("route %s %s: value must be a function or object, got %s", c.Method, c.Pattern, result.HandlerType)
	}
	if read := v.cur.staticRead(); result.HandlerType != "function" && read != "" {
		// Record it, because the value that Jsonnet now holds no longer calls
		// the native that would report it.
		v.staticReads[key] = read
		return nil, staticReadError(c, read)
	}
	return result.Result, nil
}

// storeExpr returns the Jsonnet for `req.store`. It is a hidden field, so a
// route that returns `body: req` does not dump the written data. It has one
// lazy field per collection. Jsonnet evaluates an object field only when it is
// read. A route pays for the collections it touches, and a route that touches
// none pays nothing. Inlining the snapshot would cost its whole size on every
// request.
//
// The expression stays on the request line of the snippet, so no line number
// in a route's error trace moves.
func storeExpr(store StoreReader) string {
	if store == nil {
		return "{}"
	}
	if store.Err() != nil {
		// Any read of it by the route raises the error. See storeNatives.
		return "std.native('store')('')"
	}
	names := store.Names()
	if names == nil {
		names = []string{}
	}
	encoded, _ := json.Marshal(names)
	return fmt.Sprintf("{ [c]: std.native('store')(c) for c in %s }", encoded)
}

// requestValue returns req as requestNative hands it to Jsonnet. The object is
// the one that the JSON tags of Request define, so the struct stays the single
// definition of the request object. The body is passed as decoded and is not
// copied, because it alone can be large.
func requestValue(req Request) (map[string]any, error) {
	body := req.Body
	req.Body = nil
	enc, err := json.Marshal(req.withEmptyMaps())
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(enc, &m); err != nil {
		return nil, err
	}
	if err := checkJSON(body); err != nil {
		return nil, err
	}
	m["body"] = body
	return m, nil
}

// checkJSON returns an error, worded as json.Marshal words it, if v is not
// decoded JSON. This makes it liar's error before the evaluation starts. If it
// were not checked, go-jsonnet would raise a Jsonnet error inside the
// evaluation on a value that a native cannot return.
func checkJSON(v any) error {
	switch v := v.(type) {
	case nil, bool, float64, string:
		return nil
	case []any:
		for _, e := range v {
			if err := checkJSON(e); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		for _, e := range v {
			if err := checkJSON(e); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("json: unsupported type: %T", v)
	}
}
