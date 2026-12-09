// Pet, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Pet.json.

local Contact = import 'Contact.libsonnet';

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    address: {
      geo: {
        lat: rand.between(rand.derive(rand.derive(rand.derive(seed, 1), 1), 1), 1, 1000),
        lng: rand.between(rand.derive(rand.derive(rand.derive(seed, 1), 1), 2), 1, 1000),
      },
      street: 'street-' + rand.between(rand.derive(rand.derive(seed, 1), 2), 1, 1000),
    },
    born: '2025-01-%02d' % rand.between(rand.derive(seed, 2), 1, 28),
    categoryId: rand.between(rand.derive(seed, 3), 1, 1000),
    contact: Contact.new({}, rand.derive(seed, 4)),
    id: 1,
    name: 'Rex',
    tagIds: [rand.between(rand.derive(seed, 7), 1, 1000)],
  } + fields,
}
