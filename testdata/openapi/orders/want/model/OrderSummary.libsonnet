// OrderSummary, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/OrderSummary.json.

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    by_status: {
      cancelled: rand.between(rand.derive(rand.derive(seed, 1), 1), 0, 999),
      paid: rand.between(rand.derive(rand.derive(seed, 1), 2), 0, 999),
      pending: rand.between(rand.derive(rand.derive(seed, 1), 3), 0, 999),
      shipped: rand.between(rand.derive(rand.derive(seed, 1), 4), 0, 999),
    },
    order_count: rand.between(rand.derive(seed, 2), 0, 999),
    revenue_cents: rand.between(rand.derive(seed, 3), 0, 999),
  } + fields,
}
