// Author, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Author.json.

local Person = import 'Person.libsonnet';

{
  new(fields={}, seed=0):: Person.new({}, seed) + {
    books: [],
  } + fields,
}
