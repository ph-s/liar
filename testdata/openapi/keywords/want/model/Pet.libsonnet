// Pet, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Pet.json.

local Cat = import 'Cat.libsonnet';
local Dog = import 'Dog.libsonnet';

{
  new(fields={}, seed=0)::
    local is = if std.isObject(fields) then std.get(fields, 'kind') else null;
    if is == 'dog' then Dog.new({
      kind: 'dog',
    }, seed) + fields
    else Cat.new({
      kind: 'cat',
    }, seed) + fields,
}
