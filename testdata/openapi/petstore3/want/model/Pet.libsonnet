// Pet, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Pet.json.

local Category = import 'Category.libsonnet';
local Tag = import 'Tag.libsonnet';

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    category: Category.new({}, rand.derive(seed, 1)),
    id: 10,
    name: 'doggie',
    photoUrls: ['photoUrls-' + rand.between(rand.derive(seed, 4), 1, 1000)],
    status: rand.pick(rand.derive(seed, 5), ['available', 'pending', 'sold']),
    tags: [Tag.new({}, rand.derive(seed, 6))],
  } + fields,
}
