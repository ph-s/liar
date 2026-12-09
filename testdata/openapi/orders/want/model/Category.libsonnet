// Category, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Category.json.

local rand = import 'liar/rand.libsonnet';

{
  new(fields=null, seed=0):: if fields == null then rand.pick(seed, ['electronics', 'books', 'home', 'garden', 'toys', 'sports']) else fields,
}
