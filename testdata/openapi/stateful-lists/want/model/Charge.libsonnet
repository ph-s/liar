// Charge, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Charge.json.

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    amount: 500,
    currency: 'eur',
    description: 'description-' + rand.between(rand.derive(seed, 3), 1, 1000),
    id: 'ch_1',
    object: 'charge',
  } + fields,
}
