// Account, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Account.json.

local rand = import 'liar/rand.libsonnet';

{
  // password: writeOnly, so a client sends it and no response or record shows it.
  new(fields={}, seed=0):: std.objectRemoveKey({
    balance: 1,
    code: 'AAA-00',
    handle: 'handl%03d' % rand.between(rand.derive(seed, 3), 0, 999),
    id: rand.between(rand.derive(seed, 4), 1, 1000),
    initials: '%02d' % rand.between(rand.derive(seed, 5), 0, 99),
    ratio: 0.5,
    roles: [
      'admin',
      'owner',
    ],
    scores: [rand.between(rand.derive(seed, 9), 0, 9), rand.between(rand.derive(rand.derive(seed, 9), 1), 0, 9)],
    shares: rand.between(rand.derive(seed, 10), 3, 8) * 5,
  } + fields, 'password'),
}
