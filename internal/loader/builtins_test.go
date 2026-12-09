package loader

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ph-s/liar/internal/buildinfo"
	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// TestStaleBuiltins checks that a load warns of a copy of the built-in
// libraries whose stamp this binary would not have written, if the load looks
// for a copy at one of eval.BuiltinStampPaths. A load gives no warning for a missing or a current copy.
func TestStaleBuiltins(t *testing.T) {
	t.Parallel()
	current := eval.BuiltinStamp(buildinfo.Version())
	tests := []struct {
		name   string
		router string            // relative to the project folder
		files  map[string]string // the project's files besides the router
		want   []string
	}{
		{name: "no copy", router: "liar.jsonnet"},
		{
			name:   "a current copy",
			router: "liar.jsonnet",
			files:  map[string]string{".liar/lib/liar/VERSION": current},
		},
		{
			name:   "a copy another version wrote",
			router: "liar.jsonnet",
			files:  map[string]string{".liar/lib/liar/VERSION": "v0.0.0-old\nsha256:00\n"},
			want: []string{".liar/lib/liar/VERSION: the built-in libraries beside it are not the ones this liar serves (written by liar v0.0.0-old, and this is liar " +
				buildinfo.Version() + "); to give an editor these, run `liar export libs` again"},
		},
		{
			name:   "a copy of the same version with other libraries",
			router: "liar.jsonnet",
			files:  map[string]string{".liar/lib/liar/VERSION": buildinfo.Version() + "\nsha256:00\n"},
			want: []string{".liar/lib/liar/VERSION: the built-in libraries beside it are not the ones this liar serves (both liar " +
				buildinfo.Version() + ", but a build with other libraries wrote them); to give an editor these, run `liar export libs` again"},
		},
		{
			name:   "a router in .liar/ finds the copy init wrote beside it",
			router: ".liar/liar.jsonnet",
			files:  map[string]string{".liar/lib/liar/VERSION": "v0.0.0-old\nsha256:00\n"},
			want: []string{"lib/liar/VERSION: the built-in libraries beside it are not the ones this liar serves (written by liar v0.0.0-old, and this is liar " +
				buildinfo.Version() + "); to give an editor these, run `liar export libs` again"},
		},
		{
			name:   "a copy somewhere else is not looked for",
			router: "liar.jsonnet",
			files:  map[string]string{"vendor/liar/VERSION": "v0.0.0-old\n"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			router := filepath.Join(dir, filepath.FromSlash(tt.router))
			testutil.WriteFile(t, router, "{ '/': { GET: { body: 'ok' } } }")
			for p, c := range tt.files {
				testutil.WriteFile(t, filepath.Join(dir, filepath.FromSlash(p)), c)
			}
			vm, err := eval.New(eval.Options{RouterPath: router})
			if err != nil {
				t.Fatal(err)
			}
			table, err := RouteTable(vm, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := table.Warnings(); !reflect.DeepEqual(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Errorf("warnings:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// TestRouteTableWarnsOfUnknownNatives checks that a load warns of each name
// that a router's files call through std.native and liar has no native for. A
// warning makes `liar check` exit 3.
func TestRouteTableWarnsOfUnknownNatives(t *testing.T) {
	t.Parallel()
	vm, err := eval.New(eval.Options{RouterPath: testutil.RootPath("testdata/hints/load-router.jsonnet")})
	if err != nil {
		t.Fatal(err)
	}
	table, err := RouteTable(vm, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := table.Warnings(), vm.UnknownNatives(); len(want) != 3 || !reflect.DeepEqual(got, want) {
		t.Errorf("warnings:\n got %q\nwant the three UnknownNatives finds: %q", got, want)
	}
}

// TestRouteTableWarnsOfImportErrors checks that a load warns of each file that a
// router imports and that has a static error, and still loads every route. A
// request to a route that reads such a file answers 500, and a warning makes
// `liar check` exit 3. The routes that work keep serving.
func TestRouteTableWarnsOfImportErrors(t *testing.T) {
	t.Parallel()
	vm, err := eval.New(eval.Options{RouterPath: testutil.RootPath("testdata/routers/imports-broken.jsonnet")})
	if err != nil {
		t.Fatal(err)
	}
	table, err := RouteTable(vm, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := table.Warnings(), vm.ImportErrors(); len(want) != 1 || !reflect.DeepEqual(got, want) {
		t.Errorf("warnings:\n got %q\nwant the one ImportErrors finds: %q", got, want)
	}
	if got := len(table.Rows()); got != 2 {
		t.Errorf("the table holds %d routes, want both", got)
	}
}
