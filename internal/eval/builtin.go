package eval

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/go-jsonnet"
)

// builtinPrefix is the import namespace served from the binary. It is checked
// before the filesystem, so no file on disk can shadow a library that ships
// here.
const builtinPrefix = "liar/"

//go:embed liar/*.libsonnet
var builtinFS embed.FS

// builtinContents holds each library's Contents, built once. go-jsonnet's
// import cache panics ("a different instance of Contents returned") when an
// importer returns a fresh Contents for a path it has already served. So a
// per-call MakeContents is not an option. The map is read-only after init.
var builtinContents = func() map[string]jsonnet.Contents {
	m := map[string]jsonnet.Contents{}
	for _, name := range builtinNames() {
		b, err := fs.ReadFile(builtinFS, name)
		if err != nil {
			panic(err) // an embedded file that cannot be read is a broken build
		}
		m[name] = jsonnet.MakeContents(string(b))
	}
	return m
}()

// importBuiltin resolves a builtinPrefix path from the embedded libraries.
// foundAt is the import path itself, not a synthesized absolute path.
// go-jsonnet keys its import cache on it and prints it in traces. A fake
// filesystem path would mislead the reader and could collide with a real file.
func importBuiltin(importedPath string) (jsonnet.Contents, string, error) {
	contents, ok := builtinContents[importedPath]
	if !ok {
		return jsonnet.Contents{}, "", fmt.Errorf(
			"%s: the %s import prefix is reserved for libraries shipped in the binary and is never read from disk; available: %s",
			importedPath, builtinPrefix, strings.Join(builtinNames(), ", "))
	}
	return contents, importedPath, nil
}

func builtinNames() []string {
	entries, _ := fs.ReadDir(builtinFS, "liar")
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, builtinPrefix+e.Name())
	}
	sort.Strings(names)
	return names
}

func isBuiltin(path string) bool { return strings.HasPrefix(path, builtinPrefix) }

// BuiltinFiles returns every built-in library as this binary embeds it, keyed
// by its import path ("liar/api.libsonnet"). `liar export libs` writes them out
// for an editor's language server, which cannot read the binary.
func BuiltinFiles() map[string][]byte {
	out := map[string][]byte{}
	for _, name := range builtinNames() {
		b, _ := fs.ReadFile(builtinFS, name)
		out[name] = b
	}
	return out
}

// DefaultBuiltinsDir is where `liar export libs` writes the libraries. A load
// looks for their stamp there, under the folder of the router. For a router
// kept in .liar/, it also looks in the lib/ of that .liar/ (see
// BuiltinStampPaths).
const DefaultBuiltinsDir = ".liar/lib"

// BuiltinStampFile is the stamp's path inside a copy of the libraries. It is
// beside them, in the liar/ folder that an editor's --jpath resolves `liar/...`
// against.
const BuiltinStampFile = "liar/VERSION"

// BuiltinStampPaths returns where a load looks for a stamp, for a router in
// routerDir. The first path is DefaultBuiltinsDir under routerDir. If routerDir
// is itself the .liar/ that holds `.liar/liar.jsonnet`, the second path is
// the same lib/ under it. That is where `liar export libs` puts the libraries
// when it runs beside .liar/.
func BuiltinStampPaths(routerDir string) []string {
	paths := []string{filepath.Join(routerDir, filepath.FromSlash(DefaultBuiltinsDir), filepath.FromSlash(BuiltinStampFile))}
	if filepath.Base(routerDir) == ".liar" {
		paths = append(paths, filepath.Join(routerDir, "lib", filepath.FromSlash(BuiltinStampFile)))
	}
	return paths
}

// BuiltinStamp returns the content of the VERSION file that is written beside a
// copy of the built-in libraries. It holds the version of the liar that wrote
// it, then a digest of the libraries themselves. The digest tells apart two
// builds that report the same version, as every build of a modified tree does.
// So a copy is current exactly when its stamp equals this one.
func BuiltinStamp(version string) string {
	h := sha256.New()
	for _, name := range builtinNames() {
		b, _ := fs.ReadFile(builtinFS, name)
		fmt.Fprintf(h, "%s %d\n", name, len(b))
		h.Write(b)
	}
	return fmt.Sprintf("%s\nsha256:%x\n", version, h.Sum(nil))
}
