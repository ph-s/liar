package server

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// envelopeSeeds returns what some of the routers under testdata/routers answer.
// It evaluates every route of each router with an empty request, so the corpus
// holds the envelopes that the server's own tests are written against. It
// leaves out the routers that exist to be slow or to never finish.
func envelopeSeeds(tb testing.TB) [][]byte {
	tb.Helper()
	var seeds [][]byte
	for _, name := range []string{"envelope", "valid", "methods", "precedence", "store-crud", "store-hand", "verbose", "express", "stream"} {
		file := filepath.Join(testutil.RootPath("testdata/routers"), name+".jsonnet")
		v, err := eval.New(eval.Options{RouterPath: file})
		if err != nil {
			tb.Fatalf("%s: %v", file, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		table, err := v.RouteTable(ctx)
		if err == nil {
			for _, r := range table {
				for _, m := range r.Methods {
					raw, err := v.EvaluateRoute(ctx, eval.Call{Pattern: r.Pattern, Method: m})
					if err == nil {
						seeds = append(seeds, raw)
					}
				}
			}
		}
		cancel()
	}
	return seeds
}

// FuzzDecodeEnvelope holds decodeEnvelope to its contract for any value that a
// route could resolve to. It must return without panicking and without
// changing its input. It must give either an error or an envelope that the
// server can write as it stands. Such an envelope has a status that net/http
// accepts, a delay inside its bound, and no header that the server owns. It
// has a body or a stream, never both, and every chunk's delay is inside the
// same bound.
func FuzzDecodeEnvelope(f *testing.F) {
	for _, raw := range envelopeSeeds(f) {
		f.Add(raw)
	}
	for _, s := range []string{
		`null`, `1`, `"s"`, `[]`, `{}`, `{"body":null}`, `{"body":1,"bodyy":2}`,
		`{"status":418,"body":{"teapot":true}}`, `{"status":100,"body":1}`, `{"status":204,"body":""}`,
		`{"status":200.5,"body":1}`, `{"status":"200","body":1}`, `{"body":1,"delay":50}`, `{"body":1,"delay":-1}`,
		`{"body":1,"delay":300001}`, `{"body":1,"headers":{"X-A":"b"}}`, `{"body":1,"headers":{"content-length":"9"}}`,
		`{"body":1,"headers":{"Liar":"x"}}`, `{"body":1,"headers":{"a":1}}`, `{"body":1,"headers":[]}`,
		`{"proxy":"http://localhost:5173"}`, `{"proxy":"ftp://x"}`, `{"proxy":"http://x","body":1}`, `{"proxy":1}`,
		`{"body":1,"store":{"users":{"1":{"a":1},"2":null}}}`, `{"body":1,"store":{"users":[]}}`, `{"body":1,"store":null}`,
		`{"headers":{"Content-Type":"text/event-stream"},"stream":[{"data":"a\rb","id":"1","retry":5,"delay":10}]}`,
		`{"headers":{"Content-Type":"application/x-ndjson"},"stream":[{"data":{"a":1}},{"data":null}]}`,
		`{"headers":{"Content-Type":"text/event-stream"},"stream":[{"comment":"a\r\nb"},{"comment":"","id":"2"}]}`,
		`{"headers":{"Content-Type":"text/plain"},"stream":[]}`, `{"stream":[{"data":"x"}]}`, `{"body":1,"stream":[]}`,
		`{"headers":{"Content-Type":"text/plain"},"stream":[{"data":1}]}`, `{"headers":{"Content-Type":"text/plain"},"stream":[{"data":"x","delay":-1}]}`,
		`{"body":1,"send":[{"url":"http://localhost:3000/hooks","body":{"a":1},"delay":10}]}`,
		`{"body":1,"send":[{"method":"PUT","url":"https://x/y","headers":{"X-A":"b"}}]}`, `{"body":1,"send":[]}`,
		`{"body":1,"send":{}}`, `{"body":1,"send":[{"url":"/x"}]}`, `{"body":1,"send":[{"url":"http://x","method":"G T"}]}`,
		`{"body":1,"send":[{"url":"http://x","delay":-1}]}`, `{"proxy":"http://x","send":[]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		in := append([]byte(nil), raw...)
		env, err := decodeEnvelope("GET /x", json.RawMessage(raw))
		if string(raw) != string(in) {
			t.Fatalf("decodeEnvelope changed its input: %q became %q", in, raw)
		}
		if err != nil {
			if env != nil {
				t.Fatalf("decodeEnvelope(%q) = %+v with an error %v", raw, env, err)
			}
			return
		}
		if env == nil {
			t.Fatalf("decodeEnvelope(%q) = nil, nil", raw)
		}
		if !json.Valid(raw) {
			t.Fatalf("decodeEnvelope accepted %q, which is not JSON", raw)
		}
		if env.Proxy != nil {
			if (env.Proxy.Scheme != "http" && env.Proxy.Scheme != "https") || env.Proxy.Host == "" {
				t.Fatalf("decodeEnvelope(%q): proxy %v is not an absolute http(s) URL", raw, env.Proxy)
			}
			return
		}
		if env.Status < 200 || env.Status > 599 {
			t.Fatalf("decodeEnvelope(%q): status %d", raw, env.Status)
		}
		if env.Delay < 0 || env.Delay > maxDelay {
			t.Fatalf("decodeEnvelope(%q): delay %v", raw, env.Delay)
		}
		switch {
		case env.Stream != nil:
			if env.Body != nil || bodiless(env.Status) || env.Headers.Get("Content-Type") == "" {
				t.Fatalf("decodeEnvelope(%q): a stream with body %q, status %d, Content-Type %q", raw, env.Body, env.Status, env.Headers.Get("Content-Type"))
			}
			for i, fr := range env.Stream {
				if fr.delay < 0 || fr.delay > maxDelay {
					t.Fatalf("decodeEnvelope(%q): stream[%d] delay %v", raw, i, fr.delay)
				}
			}
		case len(env.Body) == 0 || !json.Valid(env.Body):
			t.Fatalf("decodeEnvelope(%q): body %q", raw, env.Body)
		}
		for i, o := range env.Send {
			if o.URL == nil || (o.URL.Scheme != "http" && o.URL.Scheme != "https") || o.URL.Host == "" || o.Delay < 0 || o.Delay > maxDelay || o.Header == nil {
				t.Fatalf("decodeEnvelope(%q): send[%d] = %+v", raw, i, o)
			}
		}
		if env.Headers == nil {
			t.Fatalf("decodeEnvelope(%q): nil headers", raw)
		}
		for k := range env.Headers {
			if _, owned := reservedHeaders[http.CanonicalHeaderKey(k)]; owned {
				t.Fatalf("decodeEnvelope(%q) kept the server's own header %q", raw, k)
			}
		}
		if !bodiless(env.Status) && env.Headers.Get("Content-Type") == "" {
			t.Fatalf("decodeEnvelope(%q): no Content-Type for status %d", raw, env.Status)
		}
	})
}
