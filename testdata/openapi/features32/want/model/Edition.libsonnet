// Edition, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Edition.json.

local Audiobook = import 'Audiobook.libsonnet';
local OtherEdition = import 'OtherEdition.libsonnet';
local Paperback = import 'Paperback.libsonnet';

{
  new(fields={}, seed=0)::
    local is = if std.isObject(fields) then std.get(fields, 'format') else null;
    if is == 'paper' then Paperback.new({
      format: 'paper',
    }, seed) + fields
    else if is == 'audio' then Audiobook.new({
      format: 'audio',
    }, seed) + fields
    else OtherEdition.new({}, seed) + fields,
}
