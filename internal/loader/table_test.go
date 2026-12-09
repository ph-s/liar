package loader

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

var testdataDir = testutil.RootPath("testdata/routers") + "/"

func TestRouteTableRejections(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		router  string
		wantErr string
	}{
		{
			name:    "bad-value: route value is not an object mapping methods to handlers",
			router:  "bad-value.jsonnet",
			wantErr: `route "/nope": value must be an object mapping methods to handlers, got string`,
		},
		{
			// An author may try this spelling first for the initial store. A
			// visible field is a route, so without the hint the only message
			// says that it is not a path.
			name:    "store-visible: the initial store written with one colon",
			router:  "store-visible.jsonnet",
			wantErr: "the initial store is a hidden field, written `store::`",
		},
		{
			name:    "checks-visible: the checks written with one colon",
			router:  "checks-visible.jsonnet",
			wantErr: "the checks are a hidden field, written `checks::`",
		},
		{
			name:    "the first wrong route in field order is the one reported",
			router:  "bad-value-after-bad-pattern.jsonnet",
			wantErr: "must be the final segment",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vm, err := eval.New(eval.Options{RouterPath: testdataDir + tt.router})
			if err != nil {
				t.Fatal(err)
			}
			_, err = RouteTable(vm, 0)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("RouteTable(%s) = %v, want an error containing %q", tt.router, err, tt.wantErr)
			}
		})
	}
}

// TestFormatWarnings checks that FormatWarnings gives one line for each
// warning, as every path that loads a router prints it. It gives an empty
// string for no warnings, so that a caller can tell there is nothing to write.
func TestFormatWarnings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		warnings []string
		want     string
	}{
		{"none", nil, ""},
		{"one", []string{`route "/u/:id": segment ":id" is Express syntax`}, "liar: warning: route \"/u/:id\": segment \":id\" is Express syntax\n"},
		{"a check's trace keeps its own lines", []string{"a", "the router's checks:: raised an error, so nothing was checked:\nRUNTIME ERROR: x"},
			"liar: warning: a\nliar: warning: the router's checks:: raised an error, so nothing was checked:\nRUNTIME ERROR: x\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := FormatWarnings(tt.warnings); got != tt.want {
				t.Errorf("FormatWarnings = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestRouteTableWarnsOfAHiddenFieldNearOneLiarReads checks that a load names a
// hidden field that is one edit from store, checks or onError, because liar
// would otherwise skip it in silence. It does not name those three fields
// themselves, or the router's own helpers that are two or more edits away.
func TestRouteTableWarnsOfAHiddenFieldNearOneLiarReads(t *testing.T) {
	t.Parallel()
	vm, err := eval.New(eval.Options{RouterPath: testdataDir + "hidden-typos.jsonnet"})
	if err != nil {
		t.Fatal(err)
	}
	table, err := RouteTable(vm, 0)
	if err != nil {
		t.Fatal(err)
	}
	near := map[string]string{}
	for _, w := range table.Warnings() {
		var got, want string
		if _, err := fmt.Sscanf(w, "hidden field %q is not one liar reads; did you mean %q?", &got, &want); err == nil {
			near[got] = want
		}
	}
	wantNear := map[string]string{
		"check::":    "checks::",
		"stores::":   "store::",
		"Store::":    "store::",
		"chekcs::":   "checks::",
		"onerror::":  "onError::",
		"on_error::": "onError::",
	}
	if !maps.Equal(near, wantNear) {
		t.Errorf("near misses named = %v, want %v\nall warnings: %q", near, wantNear, table.Warnings())
	}
}

func TestEditsApart(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want int
	}{
		{"store", "store", 0},
		{"stores", "store", 1},
		{"stroe", "store", 1}, // two neighbours swapped
		{"state", "store", 2},
		{"on_error", "onerror", 1},
		{"", "abc", 3},
	}
	for _, tt := range tests {
		if got := editsApart(tt.a, tt.b); got != tt.want {
			t.Errorf("editsApart(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
