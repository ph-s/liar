// Product, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Product.json.

{
  new(fields={}, seed=0):: {
    category: 'electronics',
    id: 1,
    name: 'Noise-cancelling headphones',
    price_cents: 24900,
    sku: 'ELE-1001',
    stock: 37,
  } + fields,
}
