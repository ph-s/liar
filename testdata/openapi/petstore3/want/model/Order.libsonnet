// Order, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Order.json.

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    complete: rand.pick(rand.derive(seed, 1), [true, false]),
    id: 10,
    petId: 198772,
    quantity: 7,
    shipDate: '2025-01-%02dT12:00:00Z' % rand.between(rand.derive(seed, 5), 1, 28),
    status: 'approved',
  } + fields,
}
