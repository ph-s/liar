package eval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/testutil"
)

// nativeCase is one entry of testdata/natives/*.json. It holds an expression
// over the libraries that wrap a native, and either what the expression
// evaluates to or the error it raises. clock, when set, is the instant at which
// the VM's clock is frozen.
type nativeCase struct {
	Name  string          `json:"name"`
	Expr  string          `json:"expr"`
	Clock string          `json:"clock"`
	Want  json.RawMessage `json:"want"`
	Error string          `json:"error"`
}

const nativePrelude = `
local time = import 'liar/time.libsonnet';
local uuid = import 'liar/uuid.libsonnet';
local crypto = import 'liar/crypto.libsonnet';
local jwt = import 'liar/jwt.libsonnet';
local url = import 'liar/url.libsonnet';
local jsonpatch = import 'liar/jsonpatch.libsonnet';
local rand = import 'liar/rand.libsonnet';
local schema = import 'liar/schema.libsonnet';
`

// Each fixture file is one group of natives, called through its library. So a
// case holds the library member and the native it wraps to the same answer.
func TestPublicAPINatives(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(testutil.Root(t, "testdata/natives") + "/*.json")
	if err != nil || len(files) != 8 {
		t.Fatalf("fixtures: %v, %v; want the eight groups", files, err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var cases []nativeCase
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		group := strings.TrimSuffix(filepath.Base(file), ".json")
		for _, tc := range cases {
			t.Run(group+"/"+tc.Name, func(t *testing.T) {
				t.Parallel()
				opts := Options{RouterPath: anyExistingFile}
				if tc.Clock != "" {
					at, err := ParseInstant(tc.Clock)
					if err != nil {
						t.Fatal(err)
					}
					opts.Clock = FrozenClock(at)
				}
				vm, err := New(opts)
				if err != nil {
					t.Fatal(err)
				}
				out, err := vm.evalRaw(context.Background(), "<test>", nativePrelude+tc.Expr)
				if tc.Error != "" {
					if err == nil || !strings.Contains(err.Error(), tc.Error) {
						t.Fatalf("%s\n= %s, %v\nwant an error containing %q", tc.Expr, out, err, tc.Error)
					}
					return
				}
				if err != nil {
					t.Fatalf("%s: %v", tc.Expr, err)
				}
				if !testutil.SameJSON(t, string(out), string(tc.Want)) {
					t.Errorf("%s\n= %s\nwant %s", tc.Expr, testutil.CanonicalJSON(t, out), testutil.CanonicalJSON(t, tc.Want))
				}
			})
		}
	}
}

// TestPublicAPILibrariesNameTheirNatives checks two things. Every library
// member that has a native's name wraps that native. Every native that a route
// would call has a member. The libraries are what a router calls.
//
// testdata/natives/schema.json holds schema.validate, which wraps the native
// named validate. The store tests hold the store natives, which are reached
// through liar/store.libsonnet, req.store and api.list.
func TestPublicAPILibrariesNameTheirNatives(t *testing.T) {
	t.Parallel()
	vm := nativeVM(t)
	natives := map[string]bool{}
	for _, fn := range append(vm.publicAPINatives(), randNatives()...) {
		natives[fn.Name] = true
	}
	for _, lib := range []string{"time", "uuid", "crypto", "jwt", "url", "jsonpatch", "rand"} {
		src, err := os.ReadFile(testutil.Root(t, "internal/eval/liar/"+lib+".libsonnet"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := vm.evalRaw(context.Background(), "<test>", "std.objectFieldsAll(import 'liar/"+lib+".libsonnet')")
		if err != nil {
			t.Fatal(err)
		}
		var members []string
		if err := json.Unmarshal(out, &members); err != nil {
			t.Fatal(err)
		}
		for _, m := range members {
			name := lib + "." + m
			calls := strings.Contains(string(src), "std.native('"+name+"')")
			if natives[name] != calls {
				t.Errorf("%s: native registered %v, library member calls it %v", name, natives[name], calls)
			}
			delete(natives, name)
		}
	}
	for name := range natives {
		t.Errorf("native %s has no library member", name)
	}
}
