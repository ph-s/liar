// CustomerList, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/CustomerList.json.

local Customer = import 'Customer.libsonnet';

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    items: [Customer.new({}, rand.derive(seed, 1))],
    limit: rand.between(rand.derive(seed, 2), 1, 1000),
    offset: rand.between(rand.derive(seed, 3), 0, 999),
    total: rand.between(rand.derive(seed, 4), 0, 999),
  } + fields,
}
