package eval

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-jsonnet/ast"
	"github.com/google/go-jsonnet/formatter"

	"github.com/ph-s/liar/internal/testutil"
)

// TestHint covers the hints. A Jsonnet error at a std member that does not exist,
// or at a call of a native that does not exist, carries a hint that names what
// is near. An error at a field that another object does not have names std.get.
// The error's own text is never changed. An error that liar cannot read for
// certain has no hint.
func TestHint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file string
		want string
	}{
		{"std-sortby.jsonnet", "std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet"},
		{"std-ascii.jsonnet", "std has no asciiToLower; nearest in std: asciiLower"},
		{"std-substring.jsonnet", "std has no findSubstring; nearest in std: findSubstr"},
		{"std-nothing-close.jsonnet", "std has no allChars; nothing in std is close; to list what std has, evaluate std.objectFieldsAll(std)"},
		{"imported.jsonnet", "std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet"},
		{"native-typo.jsonnet", "std.native('rand.pik') is not one of liar's natives, so it is null and calling it fails; nearest: rand.pick"},
		{"native-request.jsonnet", "std.native('request') is not one of liar's natives, so it is null and calling it fails; call liar's natives through its liar/*.libsonnet libraries"},
		// An alias of std is not std as far as the span says, so the hint reads it
		// as the field of an object, which it is.
		{"std-alias.jsonnet", "s has no field sortBy; if the field can be absent, read it with std.get(s, 'sortBy'), which gives null, not an error"},
		{"other-field.jsonnet", "req has no field queryParams; if the field can be absent, read it with std.get(req, 'queryParams'), which gives null, not an error"},
		{"field-index.jsonnet", "req.query has no field sort-by; if the field can be absent, read it with std.get(req.query, 'sort-by'), which gives null, not an error"},
		{"field-multiline.jsonnet", "the object has no field sort; if the field can be absent, read it with std.get(object, 'sort'), which gives null, not an error"},
		{"field-computed.jsonnet", ""},
		{"native-known-fails.jsonnet", ""},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			v := vmFor(t, "../hints/"+tt.file)
			_, err := v.EvaluateWith(context.Background(), nil)
			if err == nil {
				t.Fatal("EvaluateWith() succeeded, want a Jsonnet error")
			}
			if got := HintOf(err); got != tt.want {
				t.Errorf("hint:\n got %q\nwant %q", got, tt.want)
			}
			if strings.Contains(err.Error(), HintPrefix) || !strings.HasPrefix(err.Error(), "RUNTIME ERROR: ") {
				t.Errorf("the error's own text changed:\n%s", err)
			}
		})
	}
}

const errorFieldHint = "error is a Jsonnet keyword, not a field name; to name a field error, write it in quotes: 'error':"

// TestErrorFieldHint covers a field named error without quotes. It is a parse
// error, and its hint names the quotes, in the router or in a file that the
// router imports. Another parse error has no hint. The sources are written in
// this test and not kept in testdata, because a file that does not parse fails
// just fmt-check.
func TestErrorFieldHint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"in the router", map[string]string{
			"liar.jsonnet": "{ '/': { GET: { status: 404, body: { error: 'nope' } } } }",
		}, errorFieldHint},
		{"in an import", map[string]string{
			"liar.jsonnet":       "{ '/': { GET: { status: 404, body: import 'lib/body.libsonnet' } } }",
			"lib/body.libsonnet": "{ error: 'nope' }",
		}, errorFieldHint},
		{"another parse error", map[string]string{
			"liar.jsonnet": "{ 'error': 'nope', err or: 1 }",
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for name, src := range tt.files {
				testutil.WriteFile(t, filepath.Join(dir, name), src)
			}
			v, err := New(Options{RouterPath: filepath.Join(dir, "liar.jsonnet")})
			if err != nil {
				t.Fatal(err)
			}
			_, err = v.EvaluateWith(context.Background(), nil)
			if err == nil {
				t.Fatal("EvaluateWith() succeeded, want a parse error")
			}
			if got := HintOf(err); got != tt.want {
				t.Errorf("hint:\n got %q\nwant %q\nerror: %v", got, tt.want, err)
			}
			if strings.Contains(err.Error(), HintPrefix) {
				t.Errorf("the error's own text changed:\n%s", err)
			}
		})
	}
}

// TestKeywordFieldHint proves that the hint is given only if the source at the
// location in the message is the keyword. A message whose location does not read
// error, or that names no file that liar can read, gives no hint.
func TestKeywordFieldHint(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "liar.jsonnet")
	testutil.WriteFile(t, file, "{\n  '/': { GET: { body: { error: 'nope' } } },\n}\n")
	const parse = ` Unexpected: "error" while parsing field definition`
	tests := []struct {
		name string
		msg  string
		want string
	}{
		{"the keyword", file + ":2:25-30" + parse, errorFieldHint},
		{"another column", file + ":2:24-29" + parse, ""},
		{"a line past the end", file + ":9:25-30" + parse, ""},
		{"a span longer than the keyword", file + ":2:25-31" + parse, ""},
		{"no file", file + ".missing:2:25-30" + parse, ""},
		{"no location", strings.TrimPrefix(parse, " "), ""},
		{"another keyword", file + `:2:25-30 Unexpected: "if" while parsing field definition`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := keywordFieldHint(tt.msg); got != tt.want {
				t.Errorf("keywordFieldHint(%q) = %q, want %q", tt.msg, got, tt.want)
			}
		})
	}
}

// TestWithHint proves that WithHint returns the error's text unchanged, with its
// wrapper, and then the hint on a line of its own. An error with no hint gives
// its text alone.
func TestWithHint(t *testing.T) {
	t.Parallel()
	trace := "RUNTIME ERROR: Field does not exist: sortBy\n\tr.jsonnet:1:1-12\t$"
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"a Jsonnet error with a hint", &Error{Msg: trace, Hint: "std has no sortBy"}, trace + "\nliar: hint: std has no sortBy"},
		{"a Jsonnet error without one", &Error{Msg: trace}, trace},
		{"wrapped", fmt.Errorf("route %q: %w", "/a", &Error{Msg: trace, Hint: "std has no sortBy"}), `route "/a": ` + trace + "\nliar: hint: std has no sortBy"},
		{"liar's own", errors.New("router must evaluate to an object, got array"), "router must evaluate to an object, got array"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := WithHint(tt.err); got != tt.want {
				t.Errorf("WithHint:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// TestHintOnARoute proves that a route's evaluation carries the hint, as a load
// or `liar eval` does.
func TestHintOnARoute(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "../hints/load-router.jsonnet")
	_, err := v.EvaluateRoute(context.Background(), Call{Pattern: "/b", Method: "GET", Req: Request{Method: "GET"}})
	want := "std.native('uuid.v4x') is not one of liar's natives, so it is null and calling it fails; nearest: uuid.v4, uuid.v5"
	if got := HintOf(err); got != want {
		t.Errorf("hint:\n got %q\nwant %q\nerror: %v", got, want, err)
	}
}

// TestUnknownNatives covers the load check. It names every literal std.native
// name that liar has no native for, in the router and in what the router
// imports. It names nothing else. It skips a known native, liar's own plumbing,
// a name that it would have to evaluate to know, and what a built-in library
// calls.
func TestUnknownNatives(t *testing.T) {
	t.Parallel()
	got := vmFor(t, "../hints/load-router.jsonnet").UnknownNatives()
	want := []string{
		"load-router.jsonnet:5:29: std.native('uuid.v4x') is not one of liar's natives, so it is null and calling it fails; nearest: uuid.v4, uuid.v5",
		"lib/natives.libsonnet:3:15: std.native('request') is not one of liar's natives, so it is null and calling it fails; call liar's natives through its liar/*.libsonnet libraries",
		"lib/natives.libsonnet:4:16: std.native('time.nw') is not one of liar's natives, so it is null and calling it fails; nearest: time.now",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("UnknownNatives:\n got %q\nwant %q", got, want)
	}

	internal := t.TempDir() + "/liar.jsonnet"
	testutil.WriteFile(t, internal, "{ '/': { GET(req): { body: std.native('"+requestNativeName+"')() } } }")
	v, err := New(Options{RouterPath: internal})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.UnknownNatives(); len(got) != 0 {
		t.Errorf("liar's own native is flagged: %q", got)
	}
}

// TestImportErrors covers the load check of the files that a router imports. It
// names each Jsonnet file with a static error, with Jsonnet's own error verbatim,
// and nothing for a file that is right or for a router whose imports are all right.
// A file that does not parse is written here, since every Jsonnet file in
// testdata is formatted.
func TestImportErrors(t *testing.T) {
	t.Parallel()
	parse := t.TempDir()
	testutil.WriteFile(t, filepath.Join(parse, "liar.jsonnet"), "local lib = import 'lib.libsonnet';\n{ '/a': { GET(req): { body: lib.hi('a') } } }\n")
	testutil.WriteFile(t, filepath.Join(parse, "lib.libsonnet"), "{\n  hi(x): 'hi ' + x,\n")
	tests := []struct {
		name, router string
		want         []string
	}{
		{"a file that does not parse", filepath.Join(parse, "liar.jsonnet"), []string{
			importError + "\n" + filepath.ToSlash(canonical(filepath.Join(parse, "lib.libsonnet"))) + ":3:1 Unexpected: end of file while parsing field definition",
		}},
		{"a file that names an unknown variable", testdataDir + "imports-broken.jsonnet", []string{
			importError + "\n" + filepath.ToSlash(testdataDir) + "imports-broken/unbound.libsonnet:3:10-18 Unknown variable: greeting",
		}},
		{"a router that reads its routes lazily", testdataDir + "lazy.jsonnet", nil},
		{"a router whose imports are right", testdataDir + "../hints/load-router.jsonnet", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v, err := New(Options{RouterPath: tt.router})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, w := range v.ImportErrors() {
				got = append(got, filepath.ToSlash(w))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ImportErrors:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// TestBuiltinsCallKnownNatives proves that every native that a built-in library
// calls is one that liar has. The load check does not read the libraries, so this
// test holds them to that rule.
func TestBuiltinsCallKnownNatives(t *testing.T) {
	t.Parallel()
	for name, src := range BuiltinFiles() {
		node, _, err := formatter.SnippetToRawAST(name, string(src))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		visit(node, func(n ast.Node) {
			if native, ok := nativeCall(n); ok && !knownNative(native) {
				t.Errorf("%s calls std.native('%s'), which liar does not have", name, native)
			}
		})
	}
}

// TestStdSpellings proves that both spellings of a std member, and of
// std.native, are read. Anything else is not std as far as the source can say.
func TestStdSpellings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		src    string
		field  string // what stdField reads, "" for nothing
		native string // what nativeCall reads, "" for nothing
	}{
		{"std.sortBy", "sortBy", ""},
		{"std['sortBy']", "sortBy", ""},
		{"s.sortBy", "", ""},
		{"std[name]", "", ""},
		{"std.native", "native", ""},
		{"std.native('rand.int')", "", "rand.int"},
		{"std.native('rand.int')(1, 2)", "", ""},
		{"std['native']('rand.int')", "", "rand.int"},
		{"std.native(name)", "", ""},
		{"std.native('a', 'b')", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			t.Parallel()
			node, _, err := formatter.SnippetToRawAST("", tt.src)
			if err != nil {
				t.Fatal(err)
			}
			field, _ := stdField(node)
			native, _ := nativeCall(node)
			if field != tt.field || native != tt.native {
				t.Errorf("stdField = %q, nativeCall = %q; want %q, %q", field, native, tt.field, tt.native)
			}
		})
	}
}

// TestSpanNodeOutOfRange proves that a location that does not fit its source is
// not a span, and never a panic. The hint is read on every failed request.
func TestSpanNodeOutOfRange(t *testing.T) {
	t.Parallel()
	src := ast.BuildSource("f.jsonnet", "{ a: std.sortBy }\n")
	at := func(bl, bc, el, ec int) ast.LocationRange {
		return ast.LocationRange{File: src, Begin: ast.Location{Line: bl, Column: bc}, End: ast.Location{Line: el, Column: ec}}
	}
	if _, n := spanNode(at(1, 6, 1, 16)); n == nil {
		t.Error("the span of std.sortBy did not parse")
	}
	for _, loc := range []ast.LocationRange{
		at(0, 0, 0, 0), at(1, 6, 1, 0), at(1, 0, 1, 16), at(1, 16, 1, 6),
		at(1, 6, 1, 99), at(1, 6, 9, 3), at(2, 1, 1, 1), {Begin: ast.Location{Line: 1, Column: 1}},
	} {
		if _, n := spanNode(loc); n != nil {
			t.Errorf("spanNode(%+v) = %T, want nil", loc, n)
		}
	}
}
