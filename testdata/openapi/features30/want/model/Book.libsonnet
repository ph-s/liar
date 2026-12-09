// Book, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Book.json.

local rand = import 'liar/rand.libsonnet';

{
  new(fields={}, seed=0):: {
    format: rand.pick(rand.derive(seed, 2), ['hardback', 'paperback']),
    id: rand.between(rand.derive(seed, 3), 1, 1000),
    isbn: '00000000-0000-4000-8000-%012d' % rand.between(rand.derive(seed, 4), 0, 999999),
    published: '2025-01-%02d' % rand.between(rand.derive(seed, 5), 1, 28),
    subtitle: 'subtitle-' + rand.between(rand.derive(seed, 6), 1, 1000),
    tags: [],
    title: 'Dune',
  } + fields,
}
