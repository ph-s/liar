package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/go-jsonnet/ast"
	"github.com/google/go-jsonnet/formatter"
	"github.com/google/go-jsonnet/toolutils"
)

// canonical returns an absolute path with its symlinks resolved. It reproduces
// go-jsonnet's own getAbsPath(p, canonicalPaths=true), so that a root and the
// same file reached as an import are one path to watch (macOS /var and
// /private/var).
//
// If the path cannot be resolved, canonical returns it unchanged. This is most
// often a watched file that has since been deleted. The path still reaches the
// watcher, which treats a path it cannot stat as absent.
func canonical(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// ImportWatch returns the paths that the hot-reload watcher stats. The set
// holds these paths, absolute and canonical (symlinks resolved):
//   - the router and every ExtFiles path
//   - each file that their import, importstr and importbin expressions name,
//     directly or indirectly, if it exists
//   - for each named file that does not exist, the nearest existing directory
//     above where it would be
//
// The mtime of that directory changes when the missing directory or file is
// created in it. Only that one directory is watched, because a router often sits
// beside a node_modules directory that a walk of the whole tree would stat for
// nothing. The set may hold a path twice, which the watcher ignores. A liar/
// import is compiled into the binary, cannot change under a running server and
// is not a file on disk, so it is left out.
//
// ImportWatch reads the import paths from each file's syntax tree and evaluates
// nothing. A tree parses whether or not the files it imports exist, so a hole in
// the tree is watched for, where go-jsonnet's FindDependencies stops at the
// first missing import. A file that does not parse is watched itself and its
// imports are not looked for. For the router, that result is the same as
// WatchRoots.
//
// As go-jsonnet does, a relative import resolves from the path that the file
// was reached by, not from where a symlink leads, and a file is walked once for
// each such path.
//
// ctx bounds the reads of the files that are parsed. A read that stalls is
// abandoned when ctx ends, and that file's imports are not looked for.
func (v *VM) ImportWatch(ctx context.Context) []string {
	reads := newRetryingImporter()
	if ctx.Done() != nil {
		reads.bind(ctx, nil)
	}
	seen := map[string]bool{}
	var out []string
	var walk func(file string, code bool)
	walk = func(file string, code bool) {
		if seen[file] {
			return
		}
		seen[file] = true
		out = append(out, canonical(file))
		for _, imp := range importsIn(reads, file, code) {
			if isBuiltin(imp.path) {
				continue
			}
			target := imp.path
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(file), target)
			}
			if _, err := os.Stat(target); err == nil {
				walk(target, imp.code)
				continue
			}
			out = append(out, nearestExisting(filepath.Dir(target)))
		}
	}
	for _, root := range v.WatchRoots() {
		walk(root, true)
	}
	return out
}

// importsIn returns every import in file, read through reads. The code argument
// says whether file is Jsonnet. It returns nothing if file is not one to open,
// cannot be read, or does not parse.
func importsIn(reads *retryingImporter, file string, code bool) []anImport {
	// A .json file imports nothing, and a dataset's documents can be megabytes
	// of JSON to parse for nothing. A FIFO or a device would stall the read. So
	// only a regular file of Jsonnet is opened.
	if fi, err := os.Stat(file); !code || err != nil || !fi.Mode().IsRegular() || strings.EqualFold(filepath.Ext(file), ".json") {
		return nil
	}
	src, _, err := reads.Import("", file)
	if err != nil {
		return nil
	}
	node, _, err := formatter.SnippetToRawAST(file, src.String())
	if err != nil {
		return nil
	}
	return importsOf(node)
}

// anImport is the literal path of one import expression. The code field is true
// for import and false for importstr and importbin.
type anImport struct {
	path string
	code bool
}

// importsOf returns every import expression in a raw syntax tree, in order.
func importsOf(node ast.Node) []anImport {
	var out []anImport
	var visit func(ast.Node)
	visit = func(n ast.Node) {
		switch i := n.(type) {
		case *ast.Import:
			out = append(out, anImport{i.File.Value, true})
		case *ast.ImportStr:
			out = append(out, anImport{i.File.Value, false})
		case *ast.ImportBin:
			out = append(out, anImport{i.File.Value, false})
		}
		for _, c := range toolutils.Children(n) {
			visit(c)
		}
	}
	visit(node)
	return out
}

// nearestExisting returns dir if it exists. Otherwise it returns the closest
// directory above dir that exists.
func nearestExisting(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return canonical(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// WatchRoots returns the always-watched files as absolute paths. These are the
// router and every ExtFiles path.
func (v *VM) WatchRoots() []string {
	roots := make([]string, 0, 1+len(v.extFiles))
	roots = append(roots, v.path)
	return append(roots, v.extFiles...)
}

// RootsOf is WatchRoots for a VM that could not be built from opts. This is most
// often because the router file does not exist. It returns the paths that a
// caller should watch to notice when the file appears.
func RootsOf(opts Options) []string {
	abs := func(p string) string {
		if a, err := filepath.Abs(p); err == nil {
			return a
		}
		return p
	}
	roots := []string{abs(opts.RouterPath)}
	for _, p := range opts.ExtFiles {
		roots = append(roots, abs(p))
	}
	return roots
}
