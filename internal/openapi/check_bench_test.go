package openapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/testutil"
)

// BenchmarkCheck measures what the data check of an imported mock adds to a load. It uses
// petstore3's mock with many clean records, and a fresh VM for each run, as every load and
// reload builds one. The two sizes are the ones BACKLOG timed by hand with liar validate. One
// is 3,000 Pets. The other is 2,000 Pets with a nested category and tag, and 2,000 Orders that
// each name one Pet.
func BenchmarkCheck(b *testing.B) {
	for _, tc := range []struct {
		pets, orders int
		nested       bool
	}{
		{pets: 3000},
		{pets: 2000, orders: 2000, nested: true},
	} {
		b.Run(fmt.Sprintf("pets-%d-orders-%d", tc.pets, tc.orders), func(b *testing.B) {
			router := checkBenchMock(b, tc.pets, tc.orders, tc.nested)
			check := func() []string {
				vm, err := eval.New(eval.Options{RouterPath: router})
				if err != nil {
					b.Fatal(err)
				}
				problems, err := vm.Checks(context.Background())
				if err != nil {
					b.Fatal(err)
				}
				return problems
			}
			if problems := check(); len(problems) > 0 {
				b.Fatalf("the records are not clean: %d problems, the first %q", len(problems), problems[0])
			}
			for b.Loop() {
				check()
			}
		})
	}
}

// checkBenchMock writes petstore3's mock to a temporary directory, with pets Pets and orders
// Orders in data/. It returns the path of the router file.
func checkBenchMock(b *testing.B, pets, orders int, nested bool) string {
	b.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures, "petstore3", "openapi.yaml"))
	if err != nil {
		b.Fatal(err)
	}
	spec, err := Parse(data)
	if err != nil {
		b.Fatal(err)
	}
	res, err := Generate(spec, Options{Source: "openapi.yaml"})
	if err != nil {
		b.Fatal(err)
	}
	dir := b.TempDir()
	for p, f := range res.Files {
		testutil.WriteFile(b, filepath.Join(dir, filepath.FromSlash(p)), string(f))
	}
	petRecs := make([]any, pets)
	for i := range pets {
		pet := map[string]any{"id": i + 1, "name": fmt.Sprintf("pet-%d", i+1), "photoUrls": []any{"https://example.com/p.png"}, "status": "available"}
		if nested {
			pet["category"] = map[string]any{"id": 1, "name": "Dogs"}
			pet["tags"] = []any{map[string]any{"id": i%5 + 1, "name": "tag"}}
		}
		petRecs[i] = pet
	}
	orderRecs := make([]any, orders)
	for i := range orders {
		orderRecs[i] = map[string]any{"id": i + 1, "petId": i%pets + 1, "quantity": 1, "shipDate": "2025-01-02T03:04:05Z", "status": "placed", "complete": false}
	}
	for name, recs := range map[string][]any{"Pet.json": petRecs, "Order.json": orderRecs} {
		enc, err := json.Marshal(recs)
		if err != nil {
			b.Fatal(err)
		}
		testutil.WriteFile(b, filepath.Join(dir, "data", name), string(enc))
	}
	return filepath.Join(dir, "liar.jsonnet")
}
