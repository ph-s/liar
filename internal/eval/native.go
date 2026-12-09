package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"

	"github.com/ph-s/liar/internal/jsonkind"
	liarrand "github.com/ph-s/liar/internal/rand"
	"github.com/ph-s/liar/internal/validate"
)

// validateNative returns std.native('validate')(schema, instance). It checks
// one JSON value against one JSON Schema from inside an evaluation. It returns
// the list of violations, which is empty when the instance holds.
//
// It exists so that a mock can check an incoming request body against the
// schema it publishes, without reimplementing JSON Schema in Jsonnet, which
// drifts from the contract. liar never validates on its own initiative. A route
// calls this native, and both arguments are ordinary JSON values.
//
// A schema that does not compile is an error, not an empty result. It is the
// mock author's bug, so it surfaces as a Jsonnet runtime error. The error names
// the native and gives the file and line of the call.
func validateNative() *jsonnet.NativeFunction {
	params := ast.Identifiers{"schema", "instance"}
	return &jsonnet.NativeFunction{
		Name:   "validate",
		Params: params,
		Func: func(args []any) (any, error) {
			if err := arity("validate", params, args); err != nil {
				return nil, err
			}
			sch, err := compileSchema(args[0])
			if err != nil {
				return nil, fmt.Errorf("std.native('validate'): %w", err)
			}
			found := sch.Violations(args[1])
			// Use []any, not []string. go-jsonnet manifests a native function's result
			// as JSON, and it walks only the any-typed shapes.
			out := make([]any, len(found))
			for i, v := range found {
				out[i] = v
			}
			return out, nil
		},
	}
}

// arity checks the argument count, which every native here does first.
// go-jsonnet already rejects a call with the wrong number of arguments before a
// native runs. So this only guards a native that is called some other way. It
// uses the same words for every native.
func arity(fn string, params ast.Identifiers, args []any) error {
	if len(args) == len(params) {
		return nil
	}
	noun := "arguments"
	if len(params) == 1 {
		noun = "argument"
	}
	names := make([]string, len(params))
	for i, p := range params {
		names[i] = string(p)
	}
	return fmt.Errorf("std.native('%s'): want %d %s (%s), got %d", fn, len(params), noun, strings.Join(names, ", "), len(args))
}

// publicAPINatives returns the natives for what a public API's responses are
// built from: time and the mock's clock, ids, signatures, tokens and URLs.
func (v *VM) publicAPINatives() []*jsonnet.NativeFunction {
	out := v.timeNatives()
	out = append(out, uuidNatives()...)
	out = append(out, hmacNative())
	out = append(out, v.jwtNatives()...)
	out = append(out, jsonpatchNative())
	return append(out, urlNatives()...)
}

// newNative returns a native that checks its arity first and prefixes every
// error with its name. So call has to report only what was wrong with which
// argument.
func newNative(name string, params ast.Identifiers, call func(args []any) (any, error)) *jsonnet.NativeFunction {
	return &jsonnet.NativeFunction{
		Name:   name,
		Params: params,
		Func: func(args []any) (any, error) {
			if err := arity(name, params, args); err != nil {
				return nil, err
			}
			v, err := call(args)
			if err != nil {
				return nil, fmt.Errorf("std.native('%s'): %w", name, err)
			}
			return v, nil
		},
	}
}

// stringArg returns v as a string, or an error if v is not a string. name is
// the parameter's name.
func stringArg(name string, v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string, got %s", name, jsonkind.Of(v))
	}
	return s, nil
}

// bytesArg returns v as bytes. v is a string, which gives its UTF-8 bytes, or
// an array of byte values, which is what std.base64DecodeBytes returns. Arrays
// are accepted because a key that a provider hands out in base64 is raw bytes,
// not text.
func bytesArg(name string, v any) ([]byte, error) {
	switch v := v.(type) {
	case string:
		return []byte(v), nil
	case []any:
		out := make([]byte, len(v))
		for i, e := range v {
			f, ok := e.(float64)
			if !ok || f < 0 || f > 255 || f != math.Trunc(f) {
				return nil, fmt.Errorf("%s must be a string or an array of bytes (whole numbers 0 to 255); element %d is %v", name, i, e)
			}
			out[i] = byte(f)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%s must be a string or an array of bytes, got %s", name, jsonkind.Of(v))
	}
}

// randNatives returns the std.native plumbing over internal/rand, the
// determinism primitive. The arithmetic and its golden test live in that
// package.
//
// The first `numbers` parameters of each native are Jsonnet numbers, which
// go-jsonnet passes to a native as float64. call receives those converted in
// nums. It receives all the raw arguments in args, for any other parameter.
func randNatives() []*jsonnet.NativeFunction {
	natives := []struct {
		name    string
		params  ast.Identifiers
		numbers int
		call    func(nums []float64, args []any) (any, error)
	}{
		{"rand.int", ast.Identifiers{"seed", "n"}, 2, func(n []float64, _ []any) (any, error) {
			return liarrand.Int(n[0], n[1])
		}},
		{"rand.derive", ast.Identifiers{"seed", "salt"}, 2, func(n []float64, _ []any) (any, error) {
			return liarrand.Derive(n[0], n[1])
		}},
		{"rand.pick", ast.Identifiers{"seed", "list"}, 1, func(n []float64, args []any) (any, error) {
			list, ok := args[1].([]any)
			if !ok {
				return nil, fmt.Errorf("list must be an array, got %T", args[1])
			}
			return liarrand.Pick(n[0], list)
		}},
		{"rand.between", ast.Identifiers{"seed", "lo", "hi"}, 3, func(n []float64, _ []any) (any, error) {
			return liarrand.Between(n[0], n[1], n[2])
		}},
	}
	out := make([]*jsonnet.NativeFunction, len(natives))
	for i, n := range natives {
		out[i] = &jsonnet.NativeFunction{
			Name:   n.name,
			Params: n.params,
			Func: func(args []any) (any, error) {
				if err := arity(n.name, n.params, args); err != nil {
					return nil, err
				}
				nums := make([]float64, n.numbers)
				for j := range nums {
					f, ok := args[j].(float64)
					if !ok {
						return nil, fmt.Errorf("std.native('%s'): %s must be a number, got %T", n.name, n.params[j], args[j])
					}
					nums[j] = f
				}
				v, err := n.call(nums, args)
				if err != nil {
					return nil, fmt.Errorf("std.native('%s'): %w", n.name, err)
				}
				return v, nil
			},
		}
	}
	return out
}

// schemaCache holds compiled schemas for every VM in the process. A route is
// re-evaluated per request, and the pool holds several VMs. Without the cache,
// the same few schemas would be parsed and resolved on every request.
//
// The key is the schema's own canonical JSON. So two spellings of one schema
// share an entry. A changed schema misses and does not go stale, which keeps
// hot reload correct.
//
// A compiled *validate.Schema is read-only. The library builds fresh per-call
// state inside Validate, so the pool's goroutines share one entry.
var schemaCache = &boundedSchemaCache{entries: map[string]*validate.Schema{}}

// maxCachedSchemas bounds schemaCache. A router has only a few schemas, but
// every edit of one adds an entry for the new text, and nothing removes the old
// entry. A long session of hot reloads would keep every one of them.
//
// At the bound, the cache starts over. The cost is one recompile per schema in
// use. That is cheaper than tracking recency for a cache this small.
const maxCachedSchemas = 256

type boundedSchemaCache struct {
	mu      sync.Mutex
	entries map[string]*validate.Schema
}

func (c *boundedSchemaCache) load(key string) (*validate.Schema, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.entries[key]
	return s, ok
}

func (c *boundedSchemaCache) store(key string, s *validate.Schema) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxCachedSchemas {
		c.entries = map[string]*validate.Schema{}
	}
	c.entries[key] = s
}

func compileSchema(v any) (*validate.Schema, error) {
	key, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("schema is not JSON: %w", err)
	}
	if cached, ok := schemaCache.load(string(key)); ok {
		return cached, nil
	}
	sch, err := validate.CompileValue(v)
	if err != nil {
		return nil, err
	}
	schemaCache.store(string(key), sch)
	return sch, nil
}

// natives returns every native function that a VM registers. Every VM registers
// all of them (serve, routes and eval alike). A native function is part of the
// language surface that a file is written against, not a per-command flag.
func (v *VM) natives() []*jsonnet.NativeFunction {
	out := []*jsonnet.NativeFunction{validateNative(), readingsNative(), v.requestNative(), v.rejectNative()}
	out = append(out, randNatives()...)
	out = append(out, v.storeNatives()...)
	return append(out, v.publicAPINatives()...)
}

// requestNativeName is the native that EvaluateRoute uses to hand a route its
// request. A router can call it like any native, so its name is one that nobody
// guesses. It is plumbing, so it stays out of every listing and doc, and it is
// free to change. Jsonnet's own std hides its plumbing the same way
// ($objectFlatMerge).
const requestNativeName = "$liar.request"

// requestNative returns the native that gives the request of the route
// evaluation in progress. Called anywhere else, it is an error.
func (v *VM) requestNative() *jsonnet.NativeFunction {
	return &jsonnet.NativeFunction{
		Name:   requestNativeName,
		Params: ast.Identifiers{},
		Func: func([]any) (any, error) {
			if v.cur.req == nil {
				return nil, fmt.Errorf("std.native('%s'): there is a request only while a route answers one", requestNativeName)
			}
			return v.cur.req, nil
		},
	}
}

// rejectNativeName is the native behind http.reject.
const rejectNativeName = "http.reject"

// rejectNative returns the native behind http.reject. It raises message as a
// Jsonnet error, unprefixed, so the error reads as the route's own text. While
// a route answers a request, it also records that the route raised the error
// on purpose. go-jsonnet flattens a native's Go error to its text, so this
// record is the only way to tell the error from any other. Two other ways were
// rejected. Matching on the text fails, because `error` can raise the same
// text. Marking every failed `assert` fails, because an `assert` also guards a
// fixture, and a broken fixture is the author's mistake, not the client's.
func (v *VM) rejectNative() *jsonnet.NativeFunction {
	params := ast.Identifiers{"message"}
	return &jsonnet.NativeFunction{
		Name:   rejectNativeName,
		Params: params,
		Func: func(args []any) (any, error) {
			if err := arity(rejectNativeName, params, args); err != nil {
				return nil, err
			}
			msg, err := stringArg("message", args[0])
			if err != nil {
				return nil, fmt.Errorf("std.native('%s'): %w", rejectNativeName, err)
			}
			if v.cur.req != nil {
				v.cur.rejected = true
			}
			return nil, errors.New(msg)
		},
	}
}

// nativeNames maps the name of every native that a VM registers to whether a
// router author may know it. liar's own plumbing is registered, so the load
// check never flags it. It is never offered as a nearest name.
var nativeNames = sync.OnceValue(func() map[string]bool {
	names := map[string]bool{}
	for _, fn := range (&VM{}).natives() {
		names[fn.Name] = fn.Name != requestNativeName
	}
	return names
})

// NativeNames returns every native that a router may call, sorted. The
// built-ins reference lists them.
func NativeNames() []string {
	var out []string
	for name, public := range nativeNames() {
		if public {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// StoreReader reads the written data for one evaluation, as one immutable
// snapshot of it. *store.Snapshot implements it. The interface is here so that
// this package does not depend on the store package.
type StoreReader interface {
	Names() []string
	Collection(name string) (map[string]any, bool)
	Get(name, key string) (any, bool)
	Rows(name string) ([]any, bool)
	NextID(name string) (float64, bool)
	// List returns a page of Rows. If field is "", it covers all rows. Otherwise
	// it keeps the rows whose field holds one of values. The page starts at offset
	// and has at most limit items. A negative limit means the rest. total is the
	// number of rows that the filter kept.
	List(name, field string, values []any, offset, limit int) (total int, items []any, ok bool)
	// Err returns why the router file's initial store could not be evaluated, or
	// nil. While it is set, reading the store fails with it.
	Err() error
}

// storeNatives returns the natives that read the written data.
//
// std.native('store')(collection) returns one collection of the data that
// clients have written, as an object that maps each record's key to the record.
// `req.store` is built from it, with one lazy field per collection. A route
// reads through it. A route that touches `req.store.orders` pays only for
// `orders`.
//
// Four more natives read less than `store` does:
// std.native('store.get')(collection, key),
// std.native('store.rows')(collection), std.native('store.list')(collection,
// field, value, offset, limit) and std.native('store.nextId')(collection). They
// return one record, the records in key order, one filtered page of them, and a
// free integer key. None of them converts the whole collection to Jsonnet
// values. That conversion is what a route over a large collection spends its
// time on. So the helpers of liar/store, and the combinators of liar/api that
// are built on them, use these natives.
//
// get returns null for a key that does not exist. That is unambiguous because a
// stored record is never null.
//
// All of them are read-only on purpose. A write is returned in the response
// envelope and applied by the server after the evaluation. A native that wrote
// would run only if Jsonnet's laziness happened to force it. It could not be
// undone if the evaluation then failed.
func (v *VM) storeNatives() []*jsonnet.NativeFunction {
	natives := []storeNative{
		{"store", ast.Identifiers{"collection"}, nil, func(name string, _ []any) (any, bool) {
			// The shared map is returned as is. go-jsonnet converts a native's result to
			// its own values without modifying it.
			return v.cur.store.Collection(name)
		}},
		{"store.get", ast.Identifiers{"collection", "key"}, func(args []any) error {
			if _, ok := args[1].(string); !ok {
				return fmt.Errorf("std.native('store.get'): key must be a string, got %T", args[1])
			}
			return nil
		}, func(name string, args []any) (any, bool) {
			if _, declared := v.cur.store.Collection(name); !declared {
				return nil, false
			}
			key, _ := args[1].(string) // check has already rejected any other type
			rec, _ := v.cur.store.Get(name, key)
			return rec, true // rec is nil, which is Jsonnet's null, when the key does not exist
		}},
		{"store.rows", ast.Identifiers{"collection"}, nil, func(name string, _ []any) (any, bool) {
			return v.cur.store.Rows(name)
		}},
		{"store.list", ast.Identifiers{"collection", "field", "value", "offset", "limit"}, func(args []any) error {
			_, _, _, _, err := listArgs(args)
			return err
		}, func(name string, args []any) (any, bool) {
			field, values, offset, limit, _ := listArgs(args)
			total, items, ok := v.cur.store.List(name, field, values, offset, limit)
			return map[string]any{"total": float64(total), "items": items}, ok
		}},
		{"store.nextId", ast.Identifiers{"collection"}, nil, func(name string, _ []any) (any, bool) {
			return v.cur.store.NextID(name)
		}},
	}
	out := make([]*jsonnet.NativeFunction, len(natives))
	for i, n := range natives {
		out[i] = &jsonnet.NativeFunction{
			Name:   n.name,
			Params: n.params,
			Func: func(args []any) (any, error) {
				return v.readStore(n, args)
			},
		}
	}
	return out
}

// storeNative describes one of the store natives. It holds what sets this
// native apart from the others. They share their checks of the call and of the
// store.
type storeNative struct {
	name   string
	params ast.Identifiers
	// check, when set, judges the arguments after the collection name. It runs
	// before the collection is looked up.
	check func(args []any) error
	// read returns the answer for the collection called name, which is args[0]. It
	// returns false if the snapshot declares no such collection. Each read makes
	// the one lookup it needs, which keeps req.store lazy per collection.
	read func(name string, args []any) (any, bool)
}

// readStore calls n with args. It returns the answer, or the reason why the
// call, the store or the collection it names cannot give one.
func (v *VM) readStore(n storeNative, args []any) (any, error) {
	if err := arity(n.name, n.params, args); err != nil {
		return nil, err
	}
	v.cur.readStore = true
	store := v.cur.store
	if store == nil {
		return nil, fmt.Errorf("std.native('%s'): the written data exists only while serving, or under `liar eval --store`", n.name)
	}
	if err := store.Err(); err != nil {
		v.cur.storeErrHit = true
		return nil, err
	}
	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("std.native('%s'): collection must be a string, got %T", n.name, args[0])
	}
	if n.check != nil {
		if err := n.check(args); err != nil {
			return nil, err
		}
	}
	out, declared := n.read(name, args)
	if !declared {
		return nil, fmt.Errorf("std.native('%s'): no collection %q (declared: %v); declare it in the liar file's hidden `store::` field", n.name, name, store.Names())
	}
	return out, nil
}

// InitialStore evaluates the router file's hidden `store::` field and returns
// its manifested JSON, or `{}` if the router declares none. The server seeds
// the written data from it on load. It does so again after an edit, to tell
// whether the edit changed it.
//
// It forces only that field, never a route. The caller keeps an error from it.
// It does not fail a load with it. A load checks the shape of the route table
// and forces nothing else. So a router whose routes never read the store keeps
// serving.
//
// ctx bounds it like any evaluation. If ctx stops it, InitialStore returns
// ctx's own error.
func (v *VM) InitialStore(ctx context.Context) (json.RawMessage, error) {
	return v.evalRaw(ctx, "<liar:store>", v.hiddenField("store", "{}"))
}

// hiddenField returns a snippet that forces the router's hidden field name and
// nothing else. The snippet gives absent if the router declares no such field.
// It also gives absent if the router is not an object. RouteTable reports that
// case.
func (v *VM) hiddenField(name, absent string) string {
	return fmt.Sprintf(`
local router = import %s;
if std.isObject(router) && std.objectHasAll(router, '%s') then router.%s else %s
`, jsonString(v.path), name, name, absent)
}

// Checks evaluates the router file's hidden `checks::` field. The field is a
// list of problems in what the router serves from, each a sentence that a load
// prints as a warning. Checks returns an empty list if the router declares
// none.
//
// Like InitialStore, it forces only that field. The caller reports its error.
// It does not fail a load with it. A problem that the checks find, or a check
// that cannot run, never stops a router that loads from serving.
func (v *VM) Checks(ctx context.Context) ([]string, error) {
	raw, err := v.evalRaw(ctx, "<liar:checks>", v.hiddenField("checks", "[]"))
	if err != nil {
		return nil, err
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	list, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("the hidden `checks::` field must be an array of strings, got %s", jsonkind.Of(value))
	}
	out := make([]string, len(list))
	for i, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("the hidden `checks::` field must be an array of strings; element %d is %s", i, jsonkind.Of(item))
		}
		out[i] = s
	}
	return out, nil
}
