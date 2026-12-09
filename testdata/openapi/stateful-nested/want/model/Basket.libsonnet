// Basket, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Basket.json.

local Item = import 'Item.libsonnet';
local Shipping = import 'Shipping.libsonnet';

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    channel: 'web',
    createdAt: '2025-01-%02dT12:00:00Z' % rand.between(rand.derive(seed, 2), 1, 28),
    id: rand.between(rand.derive(seed, 3), 1, 1000),
    items: [Item.new({}, rand.derive(seed, 4))],
    note: 'note-' + rand.between(rand.derive(seed, 5), 1, 1000),
    shipping: Shipping.new({}, rand.derive(seed, 6)),
    status: rand.pick(rand.derive(seed, 7), ['open', 'paid']),
    total: rand.between(rand.derive(seed, 8), 0, 999),
  } + fields,
}
