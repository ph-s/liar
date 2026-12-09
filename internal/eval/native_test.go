package eval

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/testutil"
)

// anyExistingFile is a VM's -f. These tests evaluate snippets and never the
// file itself. But New stats the path, so it must be a real one.
var anyExistingFile = testutil.RootPath("testdata/eval/plain.jsonnet")

func nativeVM(t *testing.T) *VM {
	t.Helper()
	vm, err := New(Options{RouterPath: anyExistingFile})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return vm
}

var orderSchemaSnippet = "local schema = import @'" + testutil.RootPath("examples/validate/schema/order.json") + "';"

func TestValidateNativeReportsEveryViolation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		instance string
		want     []string
	}{
		{
			name:     "a valid body has none",
			instance: `{ userId: 1, total: 6900, lines: [{ sku: 'SKU-1003', qty: 2 }] }`,
			want:     []string{},
		},
		{
			name:     "a missing field and a wrong type are both reported, each located",
			instance: `{ total: 6900, lines: [{ sku: 'SKU-1003', qty: 'two' }] }`,
			want: []string{
				`$: required: missing properties: ["userId"]`,
				`$.lines[0].qty: type: two has type "string", want "integer"`,
			},
		},
		{
			name:     "a body that is not an object at all fails at the root",
			instance: `'whatever'`,
			want:     []string{`$: type: whatever has type "string", want "object"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snippet := orderSchemaSnippet + "std.native('validate')(schema, " + tt.instance + ")"
			out, err := nativeVM(t).evalRaw(context.Background(), "<test>", snippet)
			if err != nil {
				t.Fatalf("evaluating: %v", err)
			}
			var got []string
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("decoding %s: %v", out, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d violation(s), want %d:\n%s", len(got), len(tt.want), strings.Join(got, "\n"))
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("violation %d is %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// TestValidateNativeRejectsASchemaItCannotResolve checks that a schema that
// does not resolve is the mock author's bug. It is an error with the call's own
// file and line, not an empty result that would let every request through. A
// remote $ref is the case that matters. There is no Loader, so a reference that
// needs the network is an error and never a fetch.
func TestValidateNativeRejectsASchemaItCannotResolve(t *testing.T) {
	t.Parallel()
	snippet := `std.native('validate')({ '$ref': 'https://example.com/order.schema.json' }, { a: 1 })`
	_, err := nativeVM(t).evalRaw(context.Background(), "<test>", snippet)
	if err == nil {
		t.Fatal("a schema with an unresolvable remote $ref was accepted")
	}
	if !strings.Contains(err.Error(), "std.native('validate')") {
		t.Errorf("the error does not name the native function: %v", err)
	}
}

// TestValidateNativeTakesPlainValues checks that the native takes two plain
// JSON values and nothing else: no file path and no surrounding router context.
// A schema passed as a value behaves the same as one imported from a file. A
// test holds this, not only a comment.
func TestValidateNativeTakesPlainValues(t *testing.T) {
	t.Parallel()
	snippet := `std.native('validate')({ type: 'object', required: ['id'] }, { nope: 1 })`
	out, err := nativeVM(t).evalRaw(context.Background(), "<test>", snippet)
	if err != nil {
		t.Fatalf("evaluating: %v", err)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decoding %s: %v", out, err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "id") {
		t.Errorf("got %q, want one violation naming the missing id", got)
	}
}

// TestRandNativesMatchThePortedArithmetic spot-checks the four rand.* natives
// against the golden values of internal/rand. This test exercises the
// std.native plumbing (argument shapes and error wrapping). The golden test in
// internal/rand proves that the arithmetic is byte-identical to the Jsonnet it
// replaces.
func TestRandNativesMatchThePortedArithmetic(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, snippet, want string
	}{
		{"int", `std.native('rand.int')(1001, 100)`, "71"},
		{"derive", `std.native('rand.derive')(1001, 1)`, "1705090036"},
		{"pick", `std.native('rand.pick')(1001, ['a', 'b', 'c', 'd', 'e', 'f', 'g'])`, `"c"`},
		{"between", `std.native('rand.between')(0, 10, 20)`, "16"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := nativeVM(t).evalRaw(context.Background(), "<test>", tt.snippet)
			if err != nil {
				t.Fatalf("evaluating: %v", err)
			}
			if strings.TrimSpace(string(out)) != tt.want {
				t.Errorf("%s = %s, want %s", tt.snippet, out, tt.want)
			}
		})
	}
}

func TestRandIntNativeRejectsNonPositiveN(t *testing.T) {
	t.Parallel()
	_, err := nativeVM(t).evalRaw(context.Background(), "<test>", `std.native('rand.int')(5, 0)`)
	if err == nil {
		t.Fatal("n=0 was accepted (should mirror the original's division-by-zero failure)")
	}
	if !strings.Contains(err.Error(), "std.native('rand.int')") {
		t.Errorf("the error does not name the native function: %v", err)
	}
}

// TestSchemaCacheIsBounded checks that schemaCache stays within its limit. The
// cache is process-wide, and a hot reload with an edited schema adds an entry.
// So it is bounded. Past its limit it starts over, instead of keeping every
// schema that this process ever compiled.
func TestSchemaCacheIsBounded(t *testing.T) {
	t.Parallel()
	for i := range 3 * maxCachedSchemas {
		schema := map[string]any{"type": "object", "required": []any{"field" + strconv.Itoa(i)}}
		sch, err := compileSchema(schema)
		if err != nil {
			t.Fatal(err)
		}
		if got := sch.Violations(map[string]any{}); len(got) != 1 {
			t.Fatalf("schema %d: violations = %v, want the missing field", i, got)
		}
		if n := schemaCache.len(); n > maxCachedSchemas {
			t.Fatalf("after %d schemas the cache holds %d, want at most %d", i+1, n, maxCachedSchemas)
		}
	}
	// A schema compiled again after a reset is the same schema.
	sch, err := compileSchema(map[string]any{"type": "string"})
	if err != nil || len(sch.Violations(1.0)) != 1 {
		t.Fatalf("compileSchema after the cache started over: %v, %v", sch, err)
	}
}

// TestRequestNative checks that the native which gives a route its request
// answers only inside a route's evaluation, under a name that nobody guesses.
// The name it had before is no native at all.
func TestRequestNative(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		snippet string
		want    string // the JSON it evaluates to, or "" for an error
		wantErr string
	}{
		{"outside a route (liar eval, a load), there is no request", "std.native('" + requestNativeName + "')()", "", "std.native('" + requestNativeName + "'): there is a request only while a route answers one"},
		{"the old name is not a native", "std.native('request')", "null", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := nativeVM(t).evalRaw(context.Background(), "<test>", tt.snippet)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || strings.TrimSpace(string(out)) != tt.want {
				t.Fatalf("got %s, %v; want %s", out, err, tt.want)
			}
		})
	}
	if slices.Contains(NativeNames(), requestNativeName) {
		t.Errorf("NativeNames lists %s, which is liar's own plumbing", requestNativeName)
	}
}

// TestVerifyNamesClockStartForANotYetValidToken checks that a token with an nbf
// after the default clock is refused with the way out: --clock start. A user
// whose clock is already the machine's has taken that way out, so the message
// does not tell them to take it again.
func TestVerifyNamesClockStartForANotYetValidToken(t *testing.T) {
	t.Parallel()
	const hint = "; to use the machine's time when liar started, serve with --clock start or LIAR_CLOCK=start"
	// An nbf in 2100, after every clock below (the real one included), and an exp
	// after that.
	snippet := `local token = std.native('jwt.sign')({ nbf: 4102444800, exp: 4200000000 }, 'secret', 'HS256', {});
std.native('jwt.verify')(token, 'secret', ['HS256']).reason`
	base := time.Date(2025, 4, 1, 12, 34, 56, 0, time.UTC)
	tests := []struct {
		name  string
		clock Clock
		want  string
	}{
		{"the default clock", Clock{}, "not valid before 2100-01-01T00:00:00Z; the mock's clock reads 2025-04-01T12:34:56Z" + hint},
		{"a clock frozen at an instant", FrozenClock(base.Add(time.Hour)), "not valid before 2100-01-01T00:00:00Z; the mock's clock reads 2025-04-01T13:34:56Z" + hint},
		{"--clock start", StartClock(base), "not valid before 2100-01-01T00:00:00Z; the mock's clock reads 2025-04-01T12:34:56Z"},
		{"--clock real", RealClock(), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm, err := New(Options{RouterPath: anyExistingFile, Clock: tt.clock})
			if err != nil {
				t.Fatal(err)
			}
			out, err := vm.evalRaw(context.Background(), "<test>", snippet)
			if err != nil {
				t.Fatal(err)
			}
			var got string
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if tt.name == "--clock real" {
				// The test cannot know the machine's time in advance, so it cannot write it
				// into want.
				tt.want = "not valid before 2100-01-01T00:00:00Z; the mock's clock reads " + got[strings.LastIndex(got, "reads ")+len("reads "):]
			}
			if got != tt.want {
				t.Errorf("reason = %q, want %q", got, tt.want)
			}
		})
	}
}

// len returns how many schemas the cache holds. Only the test of its bound
// needs it.
func (c *boundedSchemaCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
