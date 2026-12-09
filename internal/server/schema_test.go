package server

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/loader"
	"github.com/ph-s/liar/internal/router"
	"github.com/ph-s/liar/internal/store"
	"github.com/ph-s/liar/internal/testutil"
	"github.com/ph-s/liar/internal/validate"
)

// The schemas in schema/ describe what this package and the packages
// below it decode. The decoders stay in charge, because their errors name the
// route and the fix. These tests hold the schemas to the decoders. Decoding
// with the schemas instead was rejected, because it would lose those errors.

const (
	routerSchema  = "router.schema.json"
	requestSchema = "request.schema.json"
)

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func readSchema(t *testing.T, file string) map[string]any {
	t.Helper()
	var root map[string]any
	readJSON(t, testutil.Root(t, "schema/"+file), &root)
	return root
}

// compileSchema compiles the schema in file, or the one under its $defs that
// def names.
func compileSchema(t *testing.T, file, def string) *validate.Schema {
	t.Helper()
	root := readSchema(t, file)
	var v any = root
	if def != "" {
		v = map[string]any{"$ref": "#/$defs/" + def, "$defs": root["$defs"]}
	}
	s, err := validate.CompileValue(v)
	if err != nil {
		t.Fatalf("%s %s: %v", file, def, err)
	}
	return s
}

// jsonValue returns v as decoded JSON, which is what a schema validates.
func jsonValue(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSchemaFields checks that each schema has exactly the fields that liar
// reads or writes.
func TestSchemaFields(t *testing.T) {
	t.Parallel()
	request, ok := jsonValue(t, eval.Request{}).(map[string]any)
	if !ok {
		t.Fatal("a request is not a JSON object")
	}
	count, ok := request["count"].(map[string]any)
	if !ok {
		t.Fatal("count is not a JSON object")
	}
	onError := map[string]any{}
	for _, sample := range loader.OnErrorSamples {
		maps.Copy(onError, sample)
	}
	tests := []struct {
		file, def string
		want      []string
	}{
		{routerSchema, "envelope", slices.Sorted(maps.Keys(envelopeFields))},
		{routerSchema, "chunk", slices.Sorted(maps.Keys(chunkFields))},
		{routerSchema, "send", slices.Sorted(maps.Keys(sendFields))},
		{routerSchema, "error", slices.Sorted(maps.Keys(onError))},
		{requestSchema, "", slices.Sorted(maps.Keys(request))},
		{requestSchema, "count", slices.Sorted(maps.Keys(count))},
	}
	for _, tt := range tests {
		t.Run(tt.file+"/"+tt.def, func(t *testing.T) {
			t.Parallel()
			var schema struct {
				Properties map[string]any            `json:"properties"`
				Defs       map[string]map[string]any `json:"$defs"`
			}
			readJSON(t, testutil.Root(t, "schema/"+tt.file), &schema)
			properties := schema.Properties
			if tt.def != "" {
				properties, _ = schema.Defs[tt.def]["properties"].(map[string]any)
			}
			if got := slices.Sorted(maps.Keys(properties)); !slices.Equal(got, tt.want) {
				t.Errorf("properties = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestSchemaAgreesWithLiar gives each value to liar's own decoder and to the
// schema. The two must agree, except on a case marked liarOnly. That is a rule
// that the schema cannot hold, so liar refuses the value and the schema
// accepts it. The router reference lists those rules.
func TestSchemaAgreesWithLiar(t *testing.T) {
	t.Parallel()
	groups := []struct {
		file, def string
		decode    func(raw json.RawMessage) error
	}{
		{"envelopes.json", "envelope", func(raw json.RawMessage) error {
			env, err := decodeEnvelope("GET /x", raw)
			if err != nil || env.Proxy != nil {
				return err
			}
			s := &Server{}
			if _, err := s.render("route GET /x", env); err != nil {
				return err
			}
			return s.renderSend("GET /x", env)
		}},
		{"patterns.json", "pattern", func(raw json.RawMessage) error {
			var pattern string
			if err := json.Unmarshal(raw, &pattern); err != nil {
				return err
			}
			_, err := router.Load([]router.Entry{{Pattern: pattern}})
			return err
		}},
		{"stores.json", "store", func(raw json.RawMessage) error {
			s := store.New()
			s.Seed(raw, nil)
			return s.Current().Err()
		}},
		{"error-answers.json", "errorAnswer", func(raw json.RawMessage) error {
			_, headers, err := loader.OnErrorAnswer(raw)
			if err != nil || headers == nil {
				return err
			}
			_, err = decodeHeaders("onError::", headers)
			return err
		}},
	}
	for _, g := range groups {
		var cases []struct {
			Name     string          `json:"name"`
			OK       bool            `json:"ok"`
			LiarOnly bool            `json:"liarOnly"`
			Value    json.RawMessage `json:"value"`
		}
		readJSON(t, testutil.Root(t, "testdata/schema/"+g.file), &cases)
		schema := compileSchema(t, routerSchema, g.def)
		for _, c := range cases {
			t.Run(g.def+"/"+c.Name, func(t *testing.T) {
				t.Parallel()
				if err := g.decode(c.Value); (err == nil) != c.OK {
					t.Errorf("liar: error = %v, want ok = %v", err, c.OK)
				}
				want := c.OK || c.LiarOnly
				if got := schema.Accepts(jsonValue(t, c.Value)); got != want {
					t.Errorf("the schema accepts %s = %v, want %v", c.Value, got, want)
				}
			})
		}
	}
}

// TestSchemaAcceptsServedEnvelopes checks that the schema accepts each
// envelope that liar accepts from the routers the server's tests use.
func TestSchemaAcceptsServedEnvelopes(t *testing.T) {
	t.Parallel()
	schema := compileSchema(t, routerSchema, "envelope")
	accepted := 0
	for _, raw := range envelopeSeeds(t) {
		if _, err := decodeEnvelope("GET /x", raw); err != nil {
			continue
		}
		accepted++
		if v := jsonValue(t, json.RawMessage(raw)); !schema.Accepts(v) {
			t.Errorf("the schema refuses %s: %v", raw, schema.Violations(v))
		}
	}
	if accepted == 0 {
		t.Fatal("no router gave an envelope that liar accepts")
	}
}

// TestSchemaRouter checks the root of the router schema. It ties the patterns,
// the methods and the envelopes together.
func TestSchemaRouter(t *testing.T) {
	t.Parallel()
	schema := compileSchema(t, routerSchema, "")
	files, err := filepath.Glob(testutil.Root(t, "testdata/schema/routers/*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no routers: %v", err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var v any
			readJSON(t, file, &v)
			if got, want := schema.Accepts(v), strings.HasPrefix(name, "ok-"); got != want {
				t.Errorf("the schema accepts it = %v, want %v", got, want)
			}
		})
	}
}

// TestSchemaAcceptsARequest checks the request that a route is given against
// the request schema. The request came over HTTP.
func TestSchemaAcceptsARequest(t *testing.T) {
	t.Parallel()
	schema := compileSchema(t, requestSchema, "")
	s := newTestServer(t, "schema-request.jsonnet", Options{})
	tests := []struct{ name, method, target, contentType, body string }{
		{"no body", http.MethodGet, "/echo/7", "", ""},
		{"json", http.MethodPost, "/echo/a%2Fb?tag=a&tag=b&empty=", "application/json", `{"qty": 2}`},
		{"text", http.MethodPost, "/echo/7", "text/plain", "hello"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(context.Background(), tt.method, tt.target, strings.NewReader(tt.body))
			r.Header.Set("Cookie", "theme=dark")
			r.Header.Add("X-Tag", "a")
			r.Header.Add("X-Tag", "b")
			if tt.contentType != "" {
				r.Header.Set("Content-Type", tt.contentType)
			}
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body)
			}
			if v := jsonValue(t, json.RawMessage(w.Body.Bytes())); !schema.Accepts(v) {
				t.Errorf("the schema refuses %s: %v", w.Body, schema.Violations(v))
			}
		})
	}
}

// TestSchemaAcceptsOnErrorSamples checks the errors that a load gives
// onError::. TestOnErrorSamplesMatchTheRealInput holds those to the real ones.
func TestSchemaAcceptsOnErrorSamples(t *testing.T) {
	t.Parallel()
	schema := compileSchema(t, routerSchema, "error")
	for _, sample := range loader.OnErrorSamples {
		if v := jsonValue(t, sample); !schema.Accepts(v) {
			t.Errorf("the schema refuses %v: %v", sample, schema.Violations(v))
		}
	}
}

// TestSchemaExamples checks that each example and default in the schemas is
// valid under the schema that gives it. The book shows the examples.
func TestSchemaExamples(t *testing.T) {
	t.Parallel()
	for _, file := range []string{routerSchema, requestSchema} {
		root := readSchema(t, file)
		checked := 0
		var walk func(at string, node any)
		walk = func(at string, node any) {
			object, ok := node.(map[string]any)
			if !ok {
				return
			}
			values, _ := object["examples"].([]any)
			if def, ok := object["default"]; ok {
				values = append(slices.Clone(values), def)
			}
			if len(values) > 0 {
				schema := maps.Clone(object)
				schema["$defs"] = root["$defs"]
				compiled, err := validate.CompileValue(schema)
				if err != nil {
					t.Fatalf("%s: %v", at, err)
				}
				for _, v := range values {
					checked++
					if !compiled.Accepts(v) {
						t.Errorf("%s: %v does not hold: %v", at, v, compiled.Violations(v))
					}
				}
			}
			// The fields of an object are schemas only under these two
			// keywords. Nothing else here holds an example.
			for _, keyword := range []string{"properties", "$defs"} {
				children, _ := object[keyword].(map[string]any)
				for name, child := range children {
					walk(at+"/"+keyword+"/"+name, child)
				}
			}
		}
		walk(file+"#", root)
		if checked == 0 {
			t.Errorf("%s has no examples", file)
		}
	}
}
