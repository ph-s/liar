package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/go-jsonnet"
)

// FileError reports that the file a VM is built for is missing or unreadable.
// It is raised before Jsonnet reads the file. Its text names the path but not
// what the file is for, because only the caller knows that (a router or any
// other file). The caller adds it, as in "router file: " + err.
type FileError struct {
	Path string
	Err  error
}

func (e *FileError) Error() string {
	if errors.Is(e.Err, fs.ErrNotExist) {
		// os.Stat words this error differently on each platform: "stat <p>: no
		// such file or directory" on Unix, and "GetFileAttributesEx <p>: The
		// system cannot find the file specified." on Windows. This gives one
		// plain wording everywhere.
		return e.Path + ": no such file"
	}
	return e.Err.Error()
}

func (e *FileError) Unwrap() error { return e.Err }

// Options configures a VM.
type Options struct {
	// RouterPath is the path to the VM's top-level file, relative or absolute.
	RouterPath string
	// ExtVars are external variables for configuration, such as a seed, a
	// base URL or the environment. They do not carry the request. A dynamic
	// route receives the request as its argument.
	ExtVars map[string]string
	// ExtCodes are external variables whose value is Jsonnet code, not a
	// plain string. The `import` expression that `--var-file` desugars to is
	// one. They are lazy. A broken value, including a missing import path,
	// shows only when the variable is first forced. That happens per request,
	// not at load. ExtVars and ExtCodes must not share a name. The CLI rejects
	// that.
	ExtCodes map[string]string
	// ExtFiles are the raw paths behind --var-file. They are bound through
	// ExtCodes as import expressions. This field also keeps the plain paths,
	// because the hot-reload watcher needs a path to stat and a desugared
	// expression string does not give one.
	ExtFiles []string
	// MaxStack is the largest Jsonnet call-stack depth. Zero keeps
	// go-jsonnet's own default of 500. go-jsonnet reads MaxStack when it
	// builds the interpreter, and a literal 0 would mean "no frames at all",
	// which fails every evaluation. So 0 cannot also mean "unlimited". liar
	// never lowers the limit to stop runaway recursion, which is a 500 at the
	// limit. liar does not restrict which Jsonnet features a route can use,
	// for performance or any other reason.
	MaxStack int
	// Clock is the time that time.now() returns and that jwt.verify checks
	// exp and nbf against. The zero Clock is frozen at DefaultInstant.
	Clock Clock
}

// VM wraps a Jsonnet VM configured for one top-level file. It is not safe for
// concurrent use. The caller must build one VM per request or serialize
// access. internal/server owns the concurrency policy.
type VM struct {
	vm        *jsonnet.VM
	path      string   // absolute; the top-level file this VM was built for
	extFiles  []string // absolute; --var-file paths, for watching
	interrupt *interruptState
	imports   *retryingImporter
	errs      *keepingFormatter
	clock     Clock

	// cur is the route evaluation in progress, which the store natives read.
	// It is the zero value outside an evaluation. EvaluateRoute sets it and
	// clears it before returning. So no call's data outlives the call on a VM
	// that the pool hands to the next caller.
	cur callState

	// staticReads maps each static route ("METHOD /pattern") that was found
	// reading something that changes to what it read. Entries last for the
	// life of the VM, because go-jsonnet keeps the value it built that long. A
	// reload builds new VMs, and each starts with an empty map.
	staticReads map[string]string
}

// New returns a VM for the file at opts.RouterPath.
//
// New stats the file itself. A missing file then gives a *FileError that names
// the path. Jsonnet's own "couldn't open import" would name a path the user
// never typed.
func New(opts Options) (*VM, error) {
	path, err := filepath.Abs(opts.RouterPath)
	if err != nil {
		return nil, &FileError{Path: opts.RouterPath, Err: fmt.Errorf("resolving the path: %w", err)}
	}
	if _, err := os.Stat(path); err != nil {
		return nil, &FileError{Path: path, Err: err}
	}
	// This is checked here as well as on the read that the evaluation makes
	// (importer.go). A .json file that holds code then fails at load, as a
	// missing file does, and not on the first request.
	if isJSONName(path) {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, &FileError{Path: path, Err: err}
		}
		if err := plainJSON(path, src); err != nil {
			return nil, &FileError{Path: path, Err: err}
		}
	}

	// The paths resolve against the working directory. go-jsonnet's
	// FileImporter resolves the desugared `import @'file'` against it too,
	// because its importedFrom is the <extvar:name> pseudo-location, whose
	// directory is ".". So the watcher stats the same file that the
	// evaluation imports.
	extFiles := make([]string, 0, len(opts.ExtFiles))
	for _, p := range opts.ExtFiles {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("resolving ext file path %q: %w", p, err)
		}
		extFiles = append(extFiles, abs)
	}

	vm := jsonnet.MakeVM()
	v := &VM{vm: vm, path: path, extFiles: extFiles, clock: opts.Clock, staticReads: map[string]string{}}
	if opts.MaxStack > 0 {
		vm.MaxStack = opts.MaxStack
	}
	// The FileImporter is wrapped so that a read which loses the race with an
	// editor's atomic-rename save is retried and not served as a 500. See
	// importer.go. The wrapper also serves the built-in liar/ libraries.
	v.imports = newRetryingImporter()
	v.imports.root = path
	vm.Importer(v.imports)
	for _, fn := range v.natives() {
		vm.NativeFunction(fn)
	}
	v.errs = &keepingFormatter{ErrorFormatter: vm.ErrorFormatter}
	vm.ErrorFormatter = v.errs
	for k, val := range opts.ExtVars {
		vm.ExtVar(k, val)
	}
	for k, val := range opts.ExtCodes {
		vm.ExtCode(k, val)
	}

	// Without the hook a VM still evaluates. Only a VM that is asked to stop
	// at a deadline is refused (guard). A VM that is not asked is never
	// refused. So if go-jsonnet moves its EvalHook, liar loses the timeout
	// and not everything else.
	if hookLayoutOK() {
		v.interrupt = installInterrupt(vm)
	}

	return v, nil
}

// EvaluateWith imports the VM's file and returns its manifested JSON. The
// snippet name in a trace is <liar:eval>. std.native('store') and its siblings
// answer from the given data, as they do while serving. A route that reads the
// data can then be called from a file without a server. A nil store means no
// data, and reading it is an error.
//
// ctx bounds the evaluation. A context.Background() never interrupts it. A
// context from context.WithTimeout stops it after the deadline and
// EvaluateWith returns the context's own error. That error is not Jsonnet
// output, so the caller must not print it as a verbatim trace. A real
// evaluation failure is still wrapped in *Error and never reformatted. The
// caller prints its file, line and import stack verbatim.
func (v *VM) EvaluateWith(ctx context.Context, store StoreReader) (json.RawMessage, error) {
	v.cur = callState{store: store}
	defer func() { v.cur = callState{} }()
	return v.evalRaw(ctx, "<liar:eval>", "import "+jsonString(v.path))
}

// WithTimeout is like context.WithTimeout, except that a zero d means no
// bound. Every place that bounds an evaluation reads a zero timeout that way,
// and this saves each of them from handling the zero case.
func WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(parent, d)
	}
	return parent, func() {}
}
