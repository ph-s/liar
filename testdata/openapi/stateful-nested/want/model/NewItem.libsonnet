// NewItem, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/NewItem.json.

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    price: rand.between(rand.derive(seed, 1), 1, 50000),
    quantity: rand.between(rand.derive(seed, 2), 1, 9),
    sku: 'sku-' + rand.between(rand.derive(seed, 3), 1, 1000),
  } + fields,
}
