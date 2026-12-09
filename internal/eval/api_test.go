package eval

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/store"
	"github.com/ph-s/liar/internal/testutil"
)

func TestAPIRoutes(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "../api/liar.jsonnet")

	tests := []struct {
		name    string
		pattern string
		req     Request
		want    string // JSON, the handler's result
	}{
		{
			name:    "list pages with the default limit",
			pattern: "/users",
			want:    `{"body":{"total":4,"limit":20,"offset":0,"items":[{"id":1,"name":"Al","tier":"gold","active":true},{"id":2,"name":"Bob","tier":"free","active":false},{"id":3,"name":"Cy","tier":"gold","active":true},{"id":"u-4","name":"Di","tier":"free","active":true}]}}`,
		},
		{
			name:    "limit and offset select a window",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"limit": "2", "offset": "1"}},
			want:    `{"body":{"total":5,"limit":2,"offset":1,"items":[2,3]}}`,
		},
		{
			name:    "an offset past the end is an empty page",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"offset": "99"}},
			want:    `{"body":{"total":5,"limit":20,"offset":99,"items":[]}}`,
		},
		{
			name:    "a negative offset starts at the first row",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"limit": "2", "offset": "-3"}},
			want:    `{"body":{"total":5,"limit":2,"offset":-3,"items":[1,2]}}`,
		},
		{
			name:    "a negative limit is every row from the offset",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"limit": "-1", "offset": "3"}},
			want:    `{"body":{"total":5,"limit":-1,"offset":3,"items":[4,5]}}`,
		},
		{
			name:    "a limit of zero is an empty page that still counts",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"limit": "0"}},
			want:    `{"body":{"total":5,"limit":0,"offset":0,"items":[]}}`,
		},
		{
			name:    "a malformed limit is a 400 that quotes it",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"limit": "abc"}},
			want:    `{"status":400,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Bad Request","status":400,"detail":"?limit=\"abc\" is not an integer","param":"limit"}}`,
		},
		{
			name:    "a malformed offset is a 400 that quotes it",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"offset": "1.5"}},
			want:    `{"status":400,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Bad Request","status":400,"detail":"?offset=\"1.5\" is not an integer","param":"offset"}}`,
		},
		{
			name:    "an empty limit is a 400, not zero",
			pattern: "/paged",
			req:     Request{Query: map[string]string{"limit": ""}},
			want:    `{"status":400,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Bad Request","status":400,"detail":"?limit=\"\" is not an integer","param":"limit"}}`,
		},
		{
			name:    "filter matches a string field",
			pattern: "/users/filtered",
			req:     Request{Query: map[string]string{"tier": "gold", "limit": "1"}},
			want:    `{"body":{"total":2,"limit":1,"offset":0,"items":[{"id":1,"name":"Al","tier":"gold","active":true}]}}`,
		},
		{
			name:    "a filter no row matches is an empty page",
			pattern: "/users/filtered",
			req:     Request{Query: map[string]string{"tier": "platinum"}},
			want:    `{"body":{"total":0,"limit":20,"offset":0,"items":[]}}`,
		},
		{
			name:    "no filter parameter in the query returns every row",
			pattern: "/users/filtered",
			req:     Request{Query: map[string]string{"limit": "1"}},
			want:    `{"body":{"total":4,"limit":1,"offset":0,"items":[{"id":1,"name":"Al","tier":"gold","active":true}]}}`,
		},
		{
			name:    "a query value matches a number and a string field alike",
			pattern: "/users/by-id",
			req:     Request{Query: map[string]string{"id": "2", "limit": "5"}},
			want:    `{"body":{"total":1,"limit":5,"offset":0,"items":[{"id":2,"name":"Bob","tier":"free","active":false}]}}`,
		},
		{
			name:    "a query value matches a string id",
			pattern: "/users/by-id",
			req:     Request{Query: map[string]string{"id": "u-4"}},
			want:    `{"body":{"total":1,"limit":20,"offset":0,"items":[{"id":"u-4","name":"Di","tier":"free","active":true}]}}`,
		},
		{
			name:    "a leading zero is not the number it spells",
			pattern: "/users/by-id",
			req:     Request{Query: map[string]string{"id": "02"}},
			want:    `{"body":{"total":0,"limit":20,"offset":0,"items":[]}}`,
		},
		{
			name:    "a query value matches a boolean field",
			pattern: "/users/active",
			req:     Request{Query: map[string]string{"active": "false"}},
			want:    `{"body":{"total":1,"limit":20,"offset":0,"items":[{"id":2,"name":"Bob","tier":"free","active":false}]}}`,
		},
		{
			name:    "a row without the filtered field is not a match, and not an error",
			pattern: "/sparse",
			req:     Request{Query: map[string]string{"role": "buyer"}},
			want:    `{"body":{"total":2,"limit":20,"offset":0,"items":[{"id":1,"role":"buyer"},{"id":3,"role":"buyer"}]}}`,
		},
		{
			name:    "a field only some rows have filters on a boolean",
			pattern: "/sparse/vip",
			req:     Request{Query: map[string]string{"vip": "true"}},
			want:    `{"body":{"total":1,"limit":20,"offset":0,"items":[{"id":4,"role":"user","vip":true}]}}`,
		},
		{
			name:    "the exported filter works out for itself whether every row has the field",
			pattern: "/filtered-rows",
			req:     Request{Query: map[string]string{"tier": "gold"}},
			want:    `{"body":[{"id":1,"name":"Al","tier":"gold","active":true},{"id":3,"name":"Cy","tier":"gold","active":true}]}`,
		},
		{
			name:    "one finds a row by its key, numeric or not",
			pattern: "/users/{id}",
			req:     Request{Path: map[string]string{"id": "3"}},
			want:    `{"body":{"id":3,"name":"Cy","tier":"gold","active":true}}`,
		},
		{
			name:    "one finds a string key",
			pattern: "/users/{id}",
			req:     Request{Path: map[string]string{"id": "u-4"}},
			want:    `{"body":{"id":"u-4","name":"Di","tier":"free","active":true}}`,
		},
		{
			name:    "a missing row is a 404 naming the id, with no marker of its own",
			pattern: "/users/{id}",
			req:     Request{Path: map[string]string{"id": "99"}},
			want:    `{"status":404,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Not Found","status":404,"detail":"not found","id":"99"}}`,
		},
		{
			name:    "a non-numeric id reaches the same 404",
			pattern: "/users/{id}",
			req:     Request{Path: map[string]string{"id": "abc"}},
			want:    `{"status":404,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Not Found","status":404,"detail":"not found","id":"abc"}}`,
		},
		{
			name:    "one finds a row by a parameter named other than id",
			pattern: "/users/by/{userId}",
			req:     Request{Path: map[string]string{"userId": "u-4"}},
			want:    `{"body":{"id":"u-4","name":"Di","tier":"free","active":true}}`,
		},
		{
			name:    "a keyless document is listable",
			pattern: "/lines",
			req:     Request{Query: map[string]string{"limit": "2"}},
			want:    `{"body":{"total":3,"limit":2,"offset":0,"items":[{"qty":1},{"qty":2}]}}`,
		},
		{
			name:    "index keys rows by the string form of a property",
			pattern: "/index",
			want:    `{"body":{"Al":{"id":1,"name":"Al","tier":"gold","active":true},"Bob":{"id":2,"name":"Bob","tier":"free","active":false},"Cy":{"id":3,"name":"Cy","tier":"gold","active":true},"Di":{"id":"u-4","name":"Di","tier":"free","active":true}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.req.Method = "GET"
			got, err := v.EvaluateRoute(context.Background(), Call{Pattern: tt.pattern, Method: "GET", Req: tt.req})
			if err != nil {
				t.Fatalf("EvaluateRoute(): %v", err)
			}
			if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(tt.want)) {
				t.Fatalf("EvaluateRoute() = %s\nwant %s", got, tt.want)
			}
		})
	}
}

// TestAPIMisuseIsALocatedError checks that a mistake by a router author gives a
// located Jsonnet error that names the library. It never gives a silent null
// and never a 4xx.
func TestAPIMisuseIsALocatedError(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "../api/liar.jsonnet")

	tests := []struct {
		name    string
		pattern string
		want    []string
	}{
		{"one on a document with no key", "/lines/{id}", []string{"needs the document's key"}},
		{"one on a composite key", "/composite/{id}", []string{"must name one property", `["orderId","sku"]`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := v.EvaluateRoute(context.Background(), Call{Pattern: tt.pattern, Method: "GET", Req: Request{Method: "GET", Path: map[string]string{"id": "1"}}})
			if err == nil {
				t.Fatal("EvaluateRoute succeeded, want a Jsonnet error")
			}
			msg := errText(err)
			for _, want := range tt.want {
				if !strings.Contains(msg, want) {
					t.Errorf("error does not contain %q:\n%s", want, msg)
				}
			}
			if !strings.Contains(msg, "liar/api.libsonnet") {
				t.Errorf("error does not name the library that raised it:\n%s", msg)
			}
		})
	}
}

func TestErrorsLibrary(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, expr, want string
	}{
		{"notFound404 is api.one's miss", `e.notFound404(7)`, `{"status":404,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Not Found","status":404,"detail":"not found","id":7}}`},
		{"notFound404 with extras", `e.notFound404('7', { kind: 'user' })`, `{"status":404,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Not Found","status":404,"detail":"not found","id":"7","kind":"user"}}`},
		{"badRequest400", `e.badRequest400('no')`, `{"status":400,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Bad Request","status":400,"detail":"no"}}`},
		{"badRequest400 with extras", `e.badRequest400('no', { field: 'x' })`, `{"status":400,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Bad Request","status":400,"detail":"no","field":"x"}}`},
		{"unauthorized401 has a default message", `e.unauthorized401()`, `{"status":401,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Unauthorized","status":401,"detail":"authentication required"}}`},
		{"forbidden403 has a default message", `e.forbidden403()`, `{"status":403,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Forbidden","status":403,"detail":"not permitted"}}`},
		{"paymentRequired402 has a default message", `e.paymentRequired402()`, `{"status":402,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Payment Required","status":402,"detail":"payment required"}}`},
		{"response is Problem Details", `e.response(409, 'taken', { id: 1 })`, `{"status":409,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Conflict","status":409,"detail":"taken","id":1}}`},
		{"methodNotAllowed405 with allow", `e.methodNotAllowed405(allow=['GET', 'POST'])`, `{"status":405,"headers":{"Allow":"GET, POST","Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Method Not Allowed","status":405,"detail":"method not allowed"}}`},
		{"methodNotAllowed405 without allow has only the media type", `e.methodNotAllowed405()`, `{"status":405,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Method Not Allowed","status":405,"detail":"method not allowed"}}`},
		{"tooManyRequests429 with retryAfter", `e.tooManyRequests429(retryAfter=30)`, `{"status":429,"headers":{"Retry-After":"30","Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Too Many Requests","status":429,"detail":"too many requests"}}`},
		{"serviceUnavailable503 with retryAfter", `e.serviceUnavailable503(retryAfter=30)`, `{"status":503,"headers":{"Retry-After":"30","Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Service Unavailable","status":503,"detail":"service unavailable"}}`},
		{"imATeapot418's apostrophe survives", `e.imATeapot418()`, `{"status":418,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"I'm a teapot","status":418,"detail":"i'm a teapot"}}`},
		{"extra sets the title and the instance", `e.response(409, 'taken', { title: 'Name taken', instance: '/users/1' })`, `{"status":409,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Name taken","status":409,"detail":"taken","instance":"/users/1"}}`},
		{"extra sets the type", `e.response(409, 'taken', { type: 'https://example.com/taken' })`, `{"status":409,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"https://example.com/taken","title":"Conflict","status":409,"detail":"taken"}}`},
		{"extra may repeat the status", `e.response(409, 'taken', { status: 409 })`, `{"status":409,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","title":"Conflict","status":409,"detail":"taken"}}`},
		{"a status with no registered phrase has no title", `e.response(499, 'closed')`, `{"status":499,"headers":{"Content-Type":"application/problem+json"},"body":{"type":"about:blank","status":499,"detail":"closed"}}`},
		{"ok200 carries the caller's body as-is", `e.ok200({ a: 1 })`, `{"status":200,"body":{"a":1}}`},
		{"created201 with a location", `e.created201({ a: 1 }, location='/things/1')`, `{"status":201,"headers":{"Location":"/things/1"},"body":{"a":1}}`},
		{"created201 without a location has no headers", `e.created201({ a: 1 })`, `{"status":201,"body":{"a":1}}`},
		{"accepted202 defaults to no body", `e.accepted202()`, `{"status":202,"body":null}`},
		{"noContent204 is bodiless", `e.noContent204()`, `{"status":204,"body":null}`},
		{"resetContent205 is bodiless", `e.resetContent205()`, `{"status":205,"body":null}`},
		{"movedPermanently301 needs a location", `e.movedPermanently301('/new')`, `{"status":301,"headers":{"Location":"/new"},"body":null}`},
		{"notModified304 is bodiless", `e.notModified304()`, `{"status":304,"body":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := dir + "/e.jsonnet"
			testutil.WriteFile(t, path, "local e = import 'liar/errors.libsonnet';\n"+tt.expr)
			v, err := New(Options{RouterPath: path})
			if err != nil {
				t.Fatal(err)
			}
			got, err := v.EvaluateWith(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if testutil.CanonicalJSON(t, got) != testutil.CanonicalJSON(t, []byte(tt.want)) {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// TestNotFound404RefusesAKind checks that a two-argument call, written for the
// kind that notFound404 no longer takes, raises an error. The error names the
// library and the call to make. The rejected alternative is to answer with a
// body that has the id appended to it as text.
func TestNotFound404RefusesAKind(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/e.jsonnet"
	testutil.WriteFile(t, path, "(import 'liar/errors.libsonnet').notFound404('user', '7')")
	v, err := New(Options{RouterPath: path})
	if err != nil {
		t.Fatal(err)
	}
	_, err = v.EvaluateWith(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "liar/errors.libsonnet: notFound404(id, extra={}): extra must be an object of fields to add, got string") {
		t.Fatalf("EvaluateWith() = %v, want notFound404's error naming extra", err)
	}
}

// errorsLibraryFields returns every field of liar/errors.libsonnet, hidden ones
// included.
func errorsLibraryFields(t *testing.T) []string {
	t.Helper()
	path := t.TempDir() + "/fields.jsonnet"
	testutil.WriteFile(t, path, `std.objectFieldsAll(import 'liar/errors.libsonnet')`)
	v, err := New(Options{RouterPath: path})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := v.EvaluateWith(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var fields []string
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("decoding errors.libsonnet's field list: %v", err)
	}
	return fields
}

// helperStatus returns the status that a helper's name ends in, or 0 for a
// field that is not a helper.
func helperStatus(name string) int {
	code, _ := strconv.Atoi(strings.TrimLeftFunc(name, func(r rune) bool { return r < '0' || r > '9' }))
	return code
}

// TestEveryErrorHelperIsProblemDetails holds the 4xx and 5xx helpers to one
// shape. The content type is application/problem+json. The body has the type,
// status and detail of RFC 9457, and the title that RFC 9110 gives the status.
// The test lists the titles itself and does not read them from net/http,
// because net/http still has some of the older phrases.
func TestEveryErrorHelperIsProblemDetails(t *testing.T) {
	t.Parallel()
	older := map[int]string{
		413: "Content Too Large", 414: "URI Too Long", 416: "Range Not Satisfiable", 422: "Unprocessable Content",
	}
	// What a helper needs besides its defaults.
	args := map[string]string{"badRequest400": "'bad'", "notFound404": "7"}

	var names []string
	var calls []string
	for _, f := range errorsLibraryFields(t) {
		if code := helperStatus(f); code < 400 {
			continue
		}
		names = append(names, f)
		calls = append(calls, `"`+f+`": e.`+f+"("+args[f]+")")
	}
	if len(names) < 40 {
		t.Fatalf("found %d 4xx and 5xx helpers (%v), expected the whole library", len(names), names)
	}
	path := t.TempDir() + "/e.jsonnet"
	testutil.WriteFile(t, path, "local e = import 'liar/errors.libsonnet';\n{\n"+strings.Join(calls, ",\n")+"\n}")
	v, err := New(Options{RouterPath: path})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := v.EvaluateWith(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    map[string]any    `json:"body"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			code := helperStatus(name)
			r := got[name]
			wantTitle := http.StatusText(code)
			if title, ok := older[code]; ok {
				wantTitle = title
			}
			if r.Status != code || r.Headers["Content-Type"] != "application/problem+json" {
				t.Errorf("status %d, Content-Type %q; want %d, application/problem+json", r.Status, r.Headers["Content-Type"], code)
			}
			if r.Body["type"] != "about:blank" || r.Body["title"] != wantTitle || r.Body["status"] != float64(code) {
				t.Errorf("body %v; want type about:blank, title %q, status %d", r.Body, wantTitle, code)
			}
			if d, ok := r.Body["detail"].(string); !ok || d == "" {
				t.Errorf("body %v has no detail", r.Body)
			}
		})
	}
}

// TestErrorsResponseRefusesAStatusThatDiffers checks that response refuses a
// status in extra that differs from the HTTP status, and names both. RFC 9457
// says that status is the HTTP status.
func TestErrorsResponseRefusesAStatusThatDiffers(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/e.jsonnet"
	testutil.WriteFile(t, path, "(import 'liar/errors.libsonnet').response(404, 'gone', { status: 410 })")
	v, err := New(Options{RouterPath: path})
	if err != nil {
		t.Fatal(err)
	}
	_, err = v.EvaluateWith(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "extra has status 410, which differs from the HTTP status 404") {
		t.Fatalf("EvaluateWith() = %v, want an error naming both statuses", err)
	}
}

// TestErrorsLibraryCoversEveryStatus keeps "a helper for every final HTTP
// status" true. For every code that net/http names between 200 and 599, the
// library has exactly one helper that ends in that code. No helper ends in a
// code that net/http does not name.
func TestErrorsLibraryCoversEveryStatus(t *testing.T) {
	t.Parallel()
	fields := errorsLibraryFields(t)

	// The helpers that end in `code`. This is a suffix match, but only when the
	// character just before the suffix is not a digit. So the suffix of 410 does
	// not also match a future 3410.
	helpersFor := func(code int) []string {
		suffix := strconv.Itoa(code)
		var matches []string
		for _, f := range fields {
			if f == "response" || !strings.HasSuffix(f, suffix) {
				continue
			}
			if before := f[:len(f)-len(suffix)]; before != "" {
				if last := before[len(before)-1]; last >= '0' && last <= '9' {
					continue
				}
			}
			matches = append(matches, f)
		}
		return matches
	}

	for code := 200; code <= 599; code++ {
		named := http.StatusText(code)
		matches := helpersFor(code)
		if named == "" {
			if len(matches) != 0 {
				t.Errorf("status %d is not a real HTTP status, but errors.libsonnet has %v for it", code, matches)
			}
			continue
		}
		if len(matches) != 1 {
			t.Errorf("status %d (%s) wants exactly one helper, got %v", code, named, matches)
		}
	}
}

// TestAPIListStaticAndStoredAgree checks two implementations of one set of
// rules. A list over a static document is written in Jsonnet. A list over a
// stored collection is written in Go (store.list). The rules are what a
// filter's query value matches, and which window a page covers. Both
// implementations run every case here against the same rows and must give the
// same answer.
func TestAPIListStaticAndStoredAgree(t *testing.T) {
	t.Parallel()
	v := vmFor(t, "../api/lists.jsonnet")
	initial, err := v.InitialStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data := store.New()
	data.Seed(initial, nil)

	tests := []struct {
		name  string
		field string
		query map[string]string
		want  string // the body, items reduced to their ids
	}{
		{"a leading zero matches only the string", "code", map[string]string{"code": "02"}, `{"total":1,"limit":20,"offset":0,"items":[1]}`},
		{"a number matches the number and the string", "code", map[string]string{"code": "2"}, `{"total":2,"limit":20,"offset":0,"items":[2,3]}`},
		{"zero is a number", "code", map[string]string{"code": "0"}, `{"total":1,"limit":20,"offset":0,"items":[5]}`},
		{"minus zero is not", "code", map[string]string{"code": "-0"}, `{"total":0,"limit":20,"offset":0,"items":[]}`},
		{"a negative number matches the number and the string", "n", map[string]string{"n": "-5"}, `{"total":2,"limit":20,"offset":0,"items":[3,5]}`},
		{"a row without the field is never a match", "code", map[string]string{"code": "2", "limit": "-1"}, `{"total":2,"limit":-1,"offset":0,"items":[2,3]}`},
		{"true matches the boolean", "flag", map[string]string{"flag": "true"}, `{"total":2,"limit":20,"offset":0,"items":[1,5]}`},
		{"false matches the boolean and the string", "flag", map[string]string{"flag": "false"}, `{"total":2,"limit":20,"offset":0,"items":[2,3]}`},
		{"a string field holding true matches the string", "tag", map[string]string{"tag": "true"}, `{"total":1,"limit":20,"offset":0,"items":[2]}`},
		{"an object field matches nothing", "tag", map[string]string{"tag": `{"x":1}`}, `{"total":0,"limit":20,"offset":0,"items":[]}`},
		{"no filter in the query keeps every row", "code", map[string]string{"limit": "2", "offset": "1"}, `{"total":5,"limit":2,"offset":1,"items":[2,3]}`},
		{"a negative limit is the rest", "code", map[string]string{"limit": "-1", "offset": "3"}, `{"total":5,"limit":-1,"offset":3,"items":[4,5]}`},
		{"a negative offset starts at the first row", "code", map[string]string{"limit": "2", "offset": "-3"}, `{"total":5,"limit":2,"offset":-3,"items":[1,2]}`},
		{"an offset past the end is an empty page", "code", map[string]string{"offset": "99"}, `{"total":5,"limit":20,"offset":99,"items":[]}`},
		{"a limit of zero still counts", "code", map[string]string{"limit": "0"}, `{"total":5,"limit":0,"offset":0,"items":[]}`},
		{"a page of a filter counts the filter", "n", map[string]string{"n": "2", "limit": "1", "offset": "1"}, `{"total":2,"limit":1,"offset":1,"items":[4]}`},
		{"a list field matches by an item", "tags", map[string]string{"tags": "a"}, `{"total":1,"limit":20,"offset":0,"items":[1]}`},
		{"a number matches a list item and an object item, never a list inside a list", "tags", map[string]string{"tags": "2"}, `{"total":2,"limit":20,"offset":0,"items":[1,2]}`},
		{"an object item matches by a string field", "tags", map[string]string{"tags": "b"}, `{"total":1,"limit":20,"offset":0,"items":[2]}`},
		{"a fraction matches the number and the string", "price", map[string]string{"price": "9.5"}, `{"total":2,"limit":20,"offset":0,"items":[1,3]}`},
		{"a fraction below one", "price", map[string]string{"price": "0.5"}, `{"total":1,"limit":20,"offset":0,"items":[5]}`},
		{"a trailing point is not a number", "price", map[string]string{"price": "9."}, `{"total":0,"limit":20,"offset":0,"items":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, prefix := range []string{"/static/", "/stored/"} {
				pattern := prefix + tt.field
				got, err := v.EvaluateRoute(context.Background(), Call{
					Pattern: pattern, Method: "GET", Store: data.Current(),
					Req: Request{Method: "GET", Query: tt.query},
				})
				if err != nil {
					t.Fatalf("%s: %v", pattern, err)
				}
				if body := listIDs(t, got); body != testutil.CanonicalJSON(t, []byte(tt.want)) {
					t.Fatalf("%s = %s\nwant %s", pattern, body, tt.want)
				}
			}
		})
	}

	// A value that std.parseInt would raise on gives the same 400 as a value that
	// is not an integer. This holds over both lists, and it is never a 500.
	malformed := []struct {
		name, param, value, want string
	}{
		{"not an integer", "limit", "abc", `?limit=\"abc\" is not an integer`},
		{"twenty digits", "limit", "99999999999999999999", `?limit=\"99999999999999999999\" is too long: an integer of at most 15 digits`},
		{"twenty digits of offset", "offset", "99999999999999999999", `?offset=\"99999999999999999999\" is too long`},
		{"twenty digits, negative", "limit", "-99999999999999999999", "is too long"},
	}
	for _, tt := range malformed {
		t.Run("a 400: "+tt.name, func(t *testing.T) {
			var answers []string
			for _, pattern := range []string{"/static/code", "/stored/code"} {
				got, err := v.EvaluateRoute(context.Background(), Call{
					Pattern: pattern, Method: "GET", Store: data.Current(),
					Req: Request{Method: "GET", Query: map[string]string{tt.param: tt.value}},
				})
				if err != nil {
					t.Fatalf("%s: %v", pattern, err)
				}
				answers = append(answers, testutil.CanonicalJSON(t, got))
			}
			if answers[0] != answers[1] || !strings.Contains(answers[0], `"status":400`) ||
				!strings.Contains(answers[0], tt.want) || !strings.Contains(answers[0], `"param":"`+tt.param+`"`) {
				t.Fatalf("static %s, stored %s; want the same 400 naming %s", answers[0], answers[1], tt.want)
			}
		})
	}

	// Fifteen digits are still read, and so are leading zeros past them.
	for _, q := range []map[string]string{{"limit": "999999999999999"}, {"limit": "000000000000000000002"}} {
		for _, pattern := range []string{"/static/code", "/stored/code"} {
			got, err := v.EvaluateRoute(context.Background(), Call{Pattern: pattern, Method: "GET", Store: data.Current(), Req: Request{Method: "GET", Query: q}})
			if err != nil || strings.Contains(string(got), `"status":400`) {
				t.Errorf("%s ?limit=%s = %s, %v; want a page", pattern, q["limit"], got, err)
			}
		}
	}
}

// listIDs returns a list response's body with each item replaced by its id.
func listIDs(t *testing.T, raw []byte) string {
	t.Helper()
	var resp struct {
		Body struct {
			Total  float64          `json:"total"`
			Limit  float64          `json:"limit"`
			Offset float64          `json:"offset"`
			Items  []map[string]any `json:"items"`
		} `json:"body"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	ids := make([]any, len(resp.Body.Items))
	for i, item := range resp.Body.Items {
		ids[i] = item["id"]
	}
	out, _ := json.Marshal(map[string]any{"total": resp.Body.Total, "limit": resp.Body.Limit, "offset": resp.Body.Offset, "items": ids})
	return testutil.CanonicalJSON(t, out)
}

// TestAPISortBy runs api.sortBy case by case from testdata/api/sortby.json. The
// cases cover each direction, keys in order, and the tie rule. Rows that are
// equal on every key keep the order they came in, whichever direction a key
// sorts.
func TestAPISortBy(t *testing.T) {
	t.Parallel()
	runAPICases(t, "testdata/api/sortby.json", `
local orders = [
  { id: 1, total: 10, status: 'paid' },
  { id: 2, total: 30, status: 'paid' },
  { id: 3, total: 10, status: 'shipped' },
  { id: 4, total: 5, status: 'paid' },
];
local users = [{ name: 'cy' }, { name: 'al' }, { name: 'Bob' }];
`)
}

// TestAPIHelpers runs api.page, filter, sort, link, linkHeader and index case
// by case from testdata/api/helpers.json. Each case runs over a request as the
// server builds one.
func TestAPIHelpers(t *testing.T) {
	t.Parallel()
	runAPICases(t, "testdata/api/helpers.json", `
local req(query={}, queryAll=null, authority='') = {
  method: 'GET', target: '/things' + (if query == {} then '' else '?' + std.join('&', [k + '=' + query[k] for k in std.objectFields(query)])),
  scheme: 'http', authority: authority, path: {}, headers: {},
  query: query, queryAll: if queryAll == null then { [k]: [query[k]] for k in std.objectFields(query) } else queryAll,
};
local pets = [
  { id: 1, kind: 'cat', age: 3, weight: 4, tags: ['cute', 'small'] },
  { id: 2, kind: 'dog', age: 1, weight: 4.5, owners: [{ name: 'ann' }] },
  { id: 3, kind: 'cat', age: 7, tags: ['cute', 'old'] },
  { id: 4, kind: 'bird', age: 9, weight: 9 },
];
`)
}

// runAPICases evaluates each case in file, which is a nativeCase list. Each
// case runs after prelude and an import of liar/api.libsonnet as api.
func runAPICases(t *testing.T, file, prelude string) {
	t.Helper()
	raw, err := os.ReadFile(testutil.Root(t, file))
	if err != nil {
		t.Fatal(err)
	}
	var cases []nativeCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	prelude = "local api = import 'liar/api.libsonnet';\n" + prelude
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			out, err := nativeVM(t).evalRaw(context.Background(), "<test>", prelude+tc.Expr)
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
