package eval

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"
	"github.com/google/go-jsonnet/formatter"
	"github.com/google/go-jsonnet/toolutils"
)

// HintPrefix opens the one line that liar prints after a Jsonnet error it can
// say more about. The error itself is never changed. The hint is a separate line
// after it, on stderr. The file, line and import stack above the hint read as
// Jsonnet wrote them, and a client's 500 body carries the error alone.
const HintPrefix = "liar: hint: "

// HintOf returns the hint for err, without HintPrefix. It returns "" if liar has
// no hint. liar has a hint for these errors:
//   - a Jsonnet error raised at a std member that does not exist
//   - a Jsonnet error raised at a call of a native that does not exist
//   - a Jsonnet error raised at a field that another object does not have
//   - a parse error at a field named error without quotes
func HintOf(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Hint
	}
	return ""
}

// WithHint returns err's text as liar prints it to a person. The text is
// verbatim. If liar can say more about the error, the hint follows on a line of
// its own. The result is one string, so a caller that writes it as one message
// keeps any other line from landing between the two.
func WithHint(err error) string {
	if hint := HintOf(err); hint != "" {
		return err.Error() + "\n" + HintPrefix + hint
	}
	return err.Error()
}

// keepingFormatter wraps go-jsonnet's own error formatter. It still writes every
// error's text, and it also keeps the error that it formatted. The evaluate
// calls return only the text, and a hint needs the error's structure: its
// message and where it was raised.
type keepingFormatter struct {
	jsonnet.ErrorFormatter
	last error
}

func (f *keepingFormatter) Format(err error) string {
	f.last = err
	return f.ErrorFormatter.Format(err)
}

// hintFor returns the hint for the runtime error that the formatter last kept,
// or "". It reads the error's message and the source at the span where the error
// was raised. These spans give a hint:
//   - `std.<name>`, for "Field does not exist: <name>"
//   - a call of `std.native('<name>')`, for a name that liar has no native for
//   - `<object>.<name>`, for "Field does not exist: <name>" on any other object
//
// Each span is parsed, not matched as text. So an alias (`local s = std;
// s.sortBy`) is read as the field of an object, which it is, and never as std. A
// field named error without quotes is a parse error, which keywordFieldHint
// reads.
func (f *keepingFormatter) hintFor() string {
	var rt jsonnet.RuntimeError
	if !errors.As(f.last, &rt) {
		return ""
	}
	if hint := keywordFieldHint(rt.Msg); hint != "" {
		return hint
	}
	// The last frame with a location is the first line that the trace prints,
	// which is where the error was raised. A frame without a location ("During
	// manifestation") is not a span of source.
	var at *ast.LocationRange
	for i := len(rt.StackTrace) - 1; i >= 0 && at == nil; i-- {
		if rt.StackTrace[i].Loc.Begin.IsSet() {
			at = &rt.StackTrace[i].Loc
		}
	}
	if at == nil {
		return ""
	}
	text, node := spanNode(*at)
	if node == nil {
		return ""
	}
	if name, ok := stdField(node); ok && rt.Msg == "Field does not exist: "+name {
		return stdHint(name)
	}
	if name, ok := literalField(node); ok && rt.Msg == "Field does not exist: "+name {
		return fieldHint(text, name)
	}
	if call, ok := node.(*ast.Apply); ok {
		if name, ok := nativeCall(call.Target); ok && !knownNative(name) {
			return unknownNative(name)
		}
	}
	return ""
}

// errorFieldParse is the end of the parse error that go-jsonnet gives for a field
// named error without quotes, such as `{ error: 'x' }`. It follows the location
// of the keyword. This is the key that an error body most often wants.
const errorFieldParse = ` Unexpected: "error" while parsing field definition`

// keywordFieldHint returns the hint for a field named error without quotes, or
// "". A file that does not parse reaches liar only as an import that liar's own
// snippet makes. By then go-jsonnet has already flattened the parse error to
// text. So this function reads the location from the message, which is the
// parser's own. It gives the hint only if the source at that location is the
// keyword. The other hints are also read from the source, never from the
// message alone. Only error is covered. The other keywords give the same
// message but are rarely a key.
func keywordFieldHint(msg string) string {
	loc, ok := strings.CutSuffix(msg, errorFieldParse)
	if !ok {
		return ""
	}
	// loc is <file>:<line>:<begin>-<end>, where end is one past the keyword.
	// A file name can hold a colon, so loc is read from the right.
	rest, cols, ok := cutLast(loc, ":")
	if !ok {
		return ""
	}
	file, lineText, ok := cutLast(rest, ":")
	if !ok {
		return ""
	}
	beginText, endText, ok := strings.Cut(cols, "-")
	if !ok {
		return ""
	}
	line, err1 := strconv.Atoi(lineText)
	begin, err2 := strconv.Atoi(beginText)
	end, err3 := strconv.Atoi(endText)
	if err1 != nil || err2 != nil || err3 != nil {
		return ""
	}
	src, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(src), "\n")
	// Columns count bytes from 1.
	if line < 1 || line > len(lines) || begin < 1 || end-begin != len("error") || end-1 > len(lines[line-1]) {
		return ""
	}
	if lines[line-1][begin-1:end-1] != "error" {
		return ""
	}
	return "error is a Jsonnet keyword, not a field name; to name a field error, write it in quotes: 'error':"
}

func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// spanNode returns the source that a location spans, as text and as a parsed
// node. The node is nil if the location has no source to read or the text does
// not parse on its own.
func spanNode(loc ast.LocationRange) (string, ast.Node) {
	if loc.File == nil || loc.Begin.Line < 1 || loc.End.Line > len(loc.File.Lines) || loc.End.Line < loc.Begin.Line {
		return "", nil
	}
	// Columns count bytes from 1, and End is one past the span.
	lines := loc.File.Lines[loc.Begin.Line-1 : loc.End.Line]
	last := len(lines) - 1
	if loc.Begin.Column < 1 || loc.End.Column < 1 || loc.End.Column-1 > len(lines[last]) || (last == 0 && loc.Begin.Column > loc.End.Column) {
		return "", nil
	}
	parts := slices.Clone(lines)
	parts[last] = parts[last][:loc.End.Column-1]
	if loc.Begin.Column-1 > len(parts[0]) {
		return "", nil
	}
	parts[0] = parts[0][loc.Begin.Column-1:]
	text := strings.Join(parts, "")
	node, _, err := formatter.SnippetToRawAST("", text)
	if err != nil {
		return "", nil
	}
	return text, node
}

// literalField returns name for `<object>.<name>` or `<object>['<name>']`. These
// are fields whose names the source spells out.
func literalField(n ast.Node) (string, bool) {
	idx, ok := n.(*ast.Index)
	if !ok {
		return "", false
	}
	if idx.Id != nil {
		return string(*idx.Id), true
	}
	if s, ok := idx.Index.(*ast.LiteralString); ok {
		return s.Value, true
	}
	return "", false
}

// fieldHint returns what liar says about a field that an object does not have.
// In JavaScript and in Python's dict.get, an absent key reads as null. In
// Jsonnet it is an error, which a route answers with a 500. The text argument is
// the span where the error was raised, `<object>.<name>` or
// `<object>['<name>']`. The hint names the object as written there if it fits on
// one line.
func fieldHint(text, name string) string {
	object := strings.TrimSpace(text)
	if i := strings.LastIndex(object, "["); strings.HasSuffix(object, "]") && i > 0 {
		object = object[:i]
	} else {
		object = strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(object, name)), ".")
	}
	object = strings.TrimSpace(object)
	if object == "" || strings.ContainsAny(object, "\n\r") {
		return fmt.Sprintf("the object has no field %s; if the field can be absent, read it with std.get(object, '%s'), which gives null, not an error", name, name)
	}
	return fmt.Sprintf("%s has no field %s; if the field can be absent, read it with std.get(%s, '%s'), which gives null, not an error", object, name, object, name)
}

// stdField returns name for `std.<name>` or `std['<name>']`.
func stdField(n ast.Node) (string, bool) {
	idx, ok := n.(*ast.Index)
	if !ok {
		return "", false
	}
	if v, ok := idx.Target.(*ast.Var); !ok || v.Id != "std" {
		return "", false
	}
	if idx.Id != nil {
		return string(*idx.Id), true
	}
	if s, ok := idx.Index.(*ast.LiteralString); ok {
		return s.Value, true
	}
	return "", false
}

// nativeCall returns name for `std.native('<name>')`. This is the one spelling
// whose name can be known without evaluating anything. A name that is computed
// is never guessed.
func nativeCall(n ast.Node) (string, bool) {
	call, ok := n.(*ast.Apply)
	if !ok || len(call.Arguments.Positional) != 1 || len(call.Arguments.Named) != 0 {
		return "", false
	}
	if field, ok := stdField(call.Target); !ok || field != "native" {
		return "", false
	}
	s, ok := call.Arguments.Positional[0].Expr.(*ast.LiteralString)
	if !ok {
		return "", false
	}
	return s.Value, true
}

func knownNative(name string) bool {
	_, ok := nativeNames()[name]
	return ok
}

// insteadOfStd maps the name of a std function that other languages have and
// Jsonnet's std does not to what liar offers instead. It has an entry only where
// liar ships a replacement.
var insteadOfStd = map[string]string{
	"sortBy": "api.sortBy from liar/api.libsonnet",
}

func stdHint(name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "std has no %s", name)
	if near := Nearest(name, stdNames()); len(near) > 0 {
		fmt.Fprintf(&b, "; nearest in std: %s", strings.Join(near, ", "))
	} else {
		b.WriteString("; nothing in std is close; to list what std has, evaluate std.objectFieldsAll(std)")
	}
	if alt, ok := insteadOfStd[name]; ok {
		fmt.Fprintf(&b, "; for %s, use %s", name, alt)
	}
	return b.String()
}

// unknownNative returns what liar says about a std.native name that it has no
// native for. liar says it at load and when a call of the name fails.
func unknownNative(name string) string {
	text := fmt.Sprintf("std.native('%s') is not one of liar's natives, so it is null and calling it fails", name)
	if near := Nearest(name, NativeNames()); len(near) > 0 {
		return text + "; nearest: " + strings.Join(near, ", ")
	}
	return text + "; call liar's natives through its liar/*.libsonnet libraries"
}

// stdNames returns the names in this build's std, as std.objectFieldsAll(std)
// lists them. It leaves out the members whose names start with "$" or "_",
// which mark them as std's own plumbing.
var stdNames = sync.OnceValue(func() []string {
	vm := jsonnet.MakeVM()
	out, err := vm.EvaluateAnonymousSnippet("<liar:std>", "std.objectFieldsAll(std)")
	if err != nil {
		return nil
	}
	var names []string
	for n := range strings.SplitSeq(strings.Trim(out, "[] \n"), ",") {
		n = strings.Trim(strings.TrimSpace(n), `"`)
		if n != "" && !strings.HasPrefix(n, "$") && !strings.HasPrefix(n, "_") {
			names = append(names, n)
		}
	}
	return names
})

// nearestLimit is how many names a hint offers.
const nearestLimit = 3

// Nearest returns up to nearestLimit of the names that are closest to name,
// closest first. A name is close if its edit distance from name, ignoring case,
// is at most the larger of 2 and a third of name's length. A name is also close if
// one of the two names contains the other and the shorter is more than half the
// length of the longer. Names at equal distance keep their order in names.
func Nearest(name string, names []string) []string {
	want := strings.ToLower(name)
	type near struct {
		name string
		cost int
	}
	var found []near
	for _, n := range names {
		have := strings.ToLower(n)
		cost := levenshtein(want, have)
		// Containment counts only when the shorter name is more than half the
		// length of the longer. Otherwise a short std member (find, char) would
		// be near every name that happens to contain it.
		short, long := min(len(want), len(have)), max(len(want), len(have))
		contains := 2*short > long && (strings.Contains(want, have) || strings.Contains(have, want))
		if cost <= max(2, len(want)/3) || contains {
			found = append(found, near{n, cost})
		}
	}
	slices.SortStableFunc(found, func(a, b near) int { return cmp.Compare(a.cost, b.cost) })
	out := make([]string, 0, nearestLimit)
	for _, f := range found[:min(nearestLimit, len(found))] {
		out = append(out, f.name)
	}
	return out
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			sub := prev[j-1]
			if a[i-1] != b[j-1] {
				sub++
			}
			cur[j] = min(sub, prev[j]+1, cur[j-1]+1)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// UnknownNatives returns a load warning for each std.native('<name>') whose name
// liar has no native for. It looks in the router, the ExtFiles files, and every
// Jsonnet file that they import. Such a call is null, and it fails only when a
// request reaches it, with "Unexpected type null, expected function", which
// names nothing. Only a literal name is looked at. The built-in libraries are
// liar's own and are not read.
//
// Each warning names the file, with the line and column. The file name is
// relative to the router's directory if the file is inside it.
func (v *VM) UnknownNatives() []string {
	var out []string
	dir := filepath.Dir(v.path)
	for _, file := range jsonnetSources(v.WatchRoots()) {
		src, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		node, _, err := formatter.SnippetToRawAST(file, string(src))
		if err != nil {
			continue
		}
		shown := file
		if rel, err := filepath.Rel(dir, file); err == nil && !strings.HasPrefix(rel, "..") {
			shown = filepath.ToSlash(rel)
		}
		visit(node, func(n ast.Node) {
			if name, ok := nativeCall(n); ok && !knownNative(name) {
				begin := n.Loc().Begin
				out = append(out, fmt.Sprintf("%s:%d:%d: %s", shown, begin.Line, begin.Column, unknownNative(name)))
			}
		})
	}
	return out
}

// jsonnetSources returns roots and every Jsonnet file that they import, directly
// or indirectly, if the file exists and is a regular file. The result is in the
// order in which the walk first reaches each file. It leaves out a .json file, a
// file imported as text or bytes, and a built-in library, because none of them is
// Jsonnet that a router author wrote.
func jsonnetSources(roots []string) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(file string)
	walk = func(file string) {
		if seen[file] {
			return
		}
		seen[file] = true
		if fi, err := os.Stat(file); err != nil || !fi.Mode().IsRegular() || strings.EqualFold(filepath.Ext(file), ".json") {
			return
		}
		out = append(out, file)
		src, err := os.ReadFile(file)
		if err != nil {
			return
		}
		node, _, err := formatter.SnippetToRawAST(file, string(src))
		if err != nil {
			return
		}
		for _, imp := range importsOf(node) {
			if !imp.code || isBuiltin(imp.path) {
				continue
			}
			target := imp.path
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(file), target)
			}
			walk(canonical(target))
		}
	}
	for _, root := range roots {
		walk(canonical(root))
	}
	return out
}

// visit calls fn on n and every node under it.
func visit(n ast.Node, fn func(ast.Node)) {
	fn(n)
	for _, c := range toolutils.Children(n) {
		visit(c, fn)
	}
}
