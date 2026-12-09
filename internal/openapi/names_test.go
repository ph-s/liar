package openapi

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"
	"github.com/google/go-jsonnet/toolutils"
)

// TestReservedLocalsCoverEveryBindingAModelMeets checks that every other name in scope is
// reserved wherever a generated file uses a model's identifier. Then no model can be named
// into such a name. If an emitter adds a local without declaring it, this test fails on the
// fixtures, before a spec that names a schema after the local does.
func TestReservedLocalsCoverEveryBindingAModelMeets(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{
		filepath.Join("petstore3", "openapi.yaml"),
		filepath.Join("features30", "openapi.yaml"),
		filepath.Join("features31", "openapi.json"),
		filepath.Join("shop", "openapi.yaml"),
		filepath.Join("collisions", "openapi.yaml"),
		filepath.Join("plan", "uses.yaml"),
		filepath.Join("stateful-lists", "openapi.yaml"),
		filepath.Join("stateful-paths", "openapi.yaml"),
		filepath.Join("stateful-updates", "openapi.yaml"),
		filepath.Join("stateful-schemas", "openapi.yaml"),
		filepath.Join("stateful-pages", "openapi.yaml"),
	} {
		t.Run(fixture, func(t *testing.T) {
			p, _ := analyzeFixture(t, fixture)
			idents := map[ast.Identifier]bool{}
			for _, m := range p.models {
				idents[ast.Identifier(m.ident)] = true
			}
			files, err := emit(p, Options{Source: filepath.Base(fixture)})
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range slices.Sorted(maps.Keys(files)) {
				node, err := jsonnet.SnippetToAST(path, files[path])
				if err != nil {
					t.Fatalf("%s does not parse: %v", path, err)
				}
				unreserved := map[string]bool{}
				eachModelUse(node, nil, idents, func(scope []ast.Identifier) {
					for _, name := range scope {
						if !idents[name] && !reservedLocals()[string(name)] && !strings.HasPrefix(string(name), "$") {
							unreserved[string(name)] = true
						}
					}
				})
				if len(unreserved) > 0 {
					t.Errorf("%s binds %v where a model's identifier is used, and they are not reserved", path, slices.Sorted(maps.Keys(unreserved)))
				}
			}
		})
	}
}

// eachModelUse calls fn at each use of an identifier in idents. It passes fn the names in
// scope at that use.
func eachModelUse(n ast.Node, scope []ast.Identifier, idents map[ast.Identifier]bool, fn func([]ast.Identifier)) {
	switch n := n.(type) {
	case nil:
		return
	case *ast.Var:
		if idents[n.Id] {
			fn(scope)
		}
		return
	case *ast.Local:
		inner := slices.Clone(scope)
		for _, b := range n.Binds {
			inner = append(inner, b.Variable)
		}
		for _, b := range n.Binds {
			eachModelUse(b.Body, inner, idents, fn)
		}
		eachModelUse(n.Body, inner, idents, fn)
		return
	case *ast.Function:
		inner := slices.Clone(scope)
		for _, prm := range n.Parameters {
			inner = append(inner, prm.Name)
		}
		for _, prm := range n.Parameters {
			eachModelUse(prm.DefaultArg, inner, idents, fn)
		}
		eachModelUse(n.Body, inner, idents, fn)
		return
	case *ast.DesugaredObject:
		inner := slices.Clone(scope)
		for _, b := range n.Locals {
			inner = append(inner, b.Variable)
		}
		for _, b := range n.Locals {
			eachModelUse(b.Body, inner, idents, fn)
		}
		for _, f := range n.Fields {
			eachModelUse(f.Name, scope, idents, fn)
			eachModelUse(f.Body, inner, idents, fn)
		}
		for _, a := range n.Asserts {
			eachModelUse(a, inner, idents, fn)
		}
		return
	}
	for _, c := range toolutils.Children(n) {
		eachModelUse(c, scope, idents, fn)
	}
}

// TestReservedLocalsIncludeTheCheckLibrarys checks that the top-level locals of the check
// library are read from the library and are reserved.
func TestReservedLocalsIncludeTheCheckLibrarys(t *testing.T) {
	t.Parallel()
	got := topLevelLocals("check.libsonnet", checkSource)
	for _, want := range []string{"models", "data", "validate", "indexes", "served", "keySet", "undeclared", "duplicates", "problems"} {
		if !slices.Contains(got, want) {
			t.Errorf("topLevelLocals(check.libsonnet) = %v, lacks %s", got, want)
		}
		if !reservedLocals()[want] {
			t.Errorf("%s is not reserved", want)
		}
	}
}
