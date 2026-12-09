// Account, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Account.json.

local between = std.native('rand.between');
local derive = std.native('rand.derive');

{
  new(fields={}, seed=0):: {
    currency: 'currency-' + between(derive(seed, 1), 1, 1000),
    id: 'id-' + between(derive(seed, 2), 1, 1000),
    owner: 'owner-' + between(derive(seed, 3), 1, 1000),
  } + fields,
}
