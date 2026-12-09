package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// BenchmarkEvaluateRoute measures one route evaluation, through the API that
// the server calls. It runs the two requests that bound what delivering the
// request costs: a small one, and one whose body is 1 MiB, the request-body
// limit of `liar serve`.
func BenchmarkEvaluateRoute(b *testing.B) {
	small := Request{
		Method: "POST",
		Host:   "localhost",
		Scheme: "http",
		Target: "/items/7?page=2&sort=name",
		Path:   map[string]string{"id": "7"},
		Query:  map[string]string{"page": "2", "sort": "name"},
		QueryAll: map[string][]string{
			"page": {"2"},
			"sort": {"name"},
		},
		Headers: map[string]string{
			"Accept":       "application/json",
			"Content-Type": "application/json",
			"User-Agent":   "curl/8.5.0",
		},
		HeadersAll: map[string][]string{
			"Accept":       {"application/json"},
			"Content-Type": {"application/json"},
			"User-Agent":   {"curl/8.5.0"},
		},
		Cookies: map[string]string{"session": "abc"},
		Body:    map[string]any{"name": "widget", "qty": 3.0, "tags": []any{"a", "b"}},
		Count:   Count{Server: 1, Route: 1, Method: 1},
	}
	large := small
	large.Body = bodyOfSize(b, 1<<20)

	for _, bc := range []struct {
		name string
		req  Request
	}{
		{"small", small},
		{"1MiB-body", large},
	} {
		b.Run(bc.name, func(b *testing.B) {
			v, err := New(Options{RouterPath: testdataDir + "bench-request.jsonnet"})
			if err != nil {
				b.Fatal(err)
			}
			call := Call{Pattern: "/items/{id}", Method: "POST", Req: bc.req}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := v.EvaluateRoute(context.Background(), call); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// bodyOfSize returns a decoded JSON array of records whose encoding is just
// under size bytes. It has the form that json.Unmarshal hands the server as a
// request body.
func bodyOfSize(b *testing.B, size int) any {
	b.Helper()
	var records []any
	n := 2 // the brackets
	for i := 0; ; i++ {
		rec := map[string]any{"id": float64(i), "name": fmt.Sprintf("user-%06d", i), "active": i%2 == 0, "tags": []any{"x", "y"}}
		enc, _ := json.Marshal(rec)
		if n+len(enc)+1 > size {
			break
		}
		n += len(enc) + 1
		records = append(records, rec)
	}
	enc, _ := json.Marshal(records)
	var body any
	if err := json.Unmarshal(enc, &body); err != nil {
		b.Fatal(err)
	}
	return body
}
