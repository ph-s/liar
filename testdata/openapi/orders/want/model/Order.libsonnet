// Order, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Order.json.

{
  new(fields={}, seed=0):: {
    customer_id: 1,
    id: 1,
    lines: [
      {
        product_id: 1,
        quantity: 1,
        unit_price_cents: 24900,
      },
    ],
    placed_at: '2024-05-03T14:12:00Z',
    status: 'paid',
    total_cents: 24900,
  } + fields,
}
