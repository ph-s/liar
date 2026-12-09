// PatchOp, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/PatchOp.json.

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    from: 'from-' + rand.between(rand.derive(seed, 1), 1, 1000),
    op: rand.pick(rand.derive(seed, 2), ['add', 'remove', 'replace', 'move', 'copy', 'test']),
    path: 'path-' + rand.between(rand.derive(seed, 3), 1, 1000),
    value: null,
  } + fields,
}
