// What the records in ../data/ are checked against. liar import wrote it; it is yours to edit.
//
// It evaluates to a list of problems, each naming the file, the record and the field. The
// router declares it as its hidden checks:: field, so `liar serve` prints each problem as a
// warning when it loads, `liar check` fails on any, and the MCP routes tool returns
// them. For each data/ file it checks:
//   - that the file is an array of objects;
//   - each record as a route serves it, through its model's new(), against its schema;
//   - each field a record names that its model does not declare, nested records, inline
//     objects and every alternative of a oneOf or anyOf model included: a misspelt field is
//     not an error anywhere else, and the model's own value is served in its place;
//   - two records with the same key, of which a lookup only ever finds the first;
//   - a field that names a record (petId names a Pet's id, each of petIds one, parentId
//     another record of the same model) that no record in that model's data/ file has.

local Box = import '../model/Box.libsonnet';
local Crate = import '../model/Crate.libsonnet';
local Creature = import '../model/Creature.libsonnet';
local Device = import '../model/Device.libsonnet';
local Gadget = import '../model/Gadget.libsonnet';
local Member = import '../model/Member.libsonnet';
local Page = import '../model/Page.libsonnet';
local Plant = import '../model/Plant.libsonnet';
local Toy = import '../model/Toy.libsonnet';

// Each model a record can hold: the fields it declares, or null where its schema allows
// fields it does not name or rejects them itself, and its fields that hold another model's
// record or a list of them, or an inline object, described the same way.
local models = {
  Box: { fields: ['id', 'size'], nested: {} },
  Crate: { fields: ['id', 'size'], nested: {} },
  Creature: { fields: ['id', 'species'], nested: {} },
  Device: { fields: ['id', 'label'], nested: {} },
  Gadget: { fields: ['id', 'name'], nested: {} },
  Member: { fields: ['name', 'username'], nested: {} },
  Page: { fields: ['slug', 'title'], nested: {} },
  Plant: { fields: ['id', 'name'], nested: {} },
  Toy: { fields: ['id', 'name'], nested: {} },
};

// Each data/ file: its records, how a route serves one, its schema, the fields a lookup
// finds a record by, and the fields that name a record, or a list of them.
local data = {
  Box: {
    file: 'data/Box.json',
    records: import '../data/Box.json',
    new: Box.new,
    schema: import '../schema/Box.json',
    keys: ['id'],
    refs: {},
  },
  Crate: {
    file: 'data/Crate.json',
    records: import '../data/Crate.json',
    new: Crate.new,
    schema: import '../schema/Crate.json',
    keys: ['id'],
    refs: {},
  },
  Creature: {
    file: 'data/Creature.json',
    records: import '../data/Creature.json',
    new: Creature.new,
    schema: import '../schema/Creature.json',
    keys: ['id'],
    refs: {},
  },
  Device: {
    file: 'data/Device.json',
    records: import '../data/Device.json',
    new: Device.new,
    schema: import '../schema/Device.json',
    keys: ['id'],
    refs: {},
  },
  Gadget: {
    file: 'data/Gadget.json',
    records: import '../data/Gadget.json',
    new: Gadget.new,
    schema: import '../schema/Gadget.json',
    keys: ['id'],
    refs: {},
  },
  Member: {
    file: 'data/Member.json',
    records: import '../data/Member.json',
    new: Member.new,
    schema: import '../schema/Member.json',
    keys: ['username'],
    refs: {},
  },
  Page: {
    file: 'data/Page.json',
    records: import '../data/Page.json',
    new: Page.new,
    schema: import '../schema/Page.json',
    keys: ['slug'],
    refs: {},
  },
  Plant: {
    file: 'data/Plant.json',
    records: import '../data/Plant.json',
    new: Plant.new,
    schema: import '../schema/Plant.json',
    keys: [],
    refs: {},
  },
  Toy: {
    file: 'data/Toy.json',
    records: import '../data/Toy.json',
    new: Toy.new,
    schema: import '../schema/Toy.json',
    keys: ['id'],
    refs: {},
  },
};

local validate = (import 'liar/schema.libsonnet').validate;

local indexes(xs) = std.range(0, std.length(xs) - 1);

// Each record as a route serves it, or null where it is not an object.
local served = {
  [name]: [
    if std.isObject(r) then data[name].new(r) else null
    for r in (if std.isArray(data[name].records) then data[name].records else [])
  ]
  for name in std.objectFields(data)
};

// The values field holds in model's records, as an object whose fields are the strings they
// print as: std.objectHas finds one at once, where std.setMember reads the whole list.
local keySet(model, field) = {
  [k]: true
  for k in std.set([std.toString(r[field]) for r in served[model] if r != null && std.objectHas(r, field) && r[field] != null])
};

// Each model's entry with its name, built once rather than per record.
local named = { [n]: models[n] { name: n } for n in std.objectFields(models) };

// A model's entry, by name, or an inline object's own, which carries its name.
local shapeOf(n) = if std.isString(n) then named[n] else n;

// The fields value names that its shape does not declare, then the same in its nested values.
local undeclared(shape, value, path) =
  local m = shapeOf(shape);
  if !std.isObject(value) then []
  else
    (if m.fields == null then [] else [
       '%s.%s: not a field of %s' % [path, k, m.name]
       for k in std.objectFields(value)
       if !std.member(m.fields, k)
     ])
    + std.flattenArrays([
      if std.isArray(value[k]) then
        std.flattenArrays([undeclared(m.nested[k], value[k][i], '%s.%s[%d]' % [path, k, i]) for i in indexes(value[k])])
      else undeclared(m.nested[k], value[k], path + '.' + k)
      for k in std.objectFields(m.nested)
      if std.objectHas(value, k)
    ]);

// The records after the first with the same key: a lookup never finds them. std.sort is
// stable, so the records of one key stay in file order and the first of each run is the one
// a lookup finds.
local duplicates(name, key) =
  local d = data[name];
  local rs = served[name];
  local value(i) = std.toString(rs[i][key]);
  local sorted = std.sort([i for i in indexes(rs) if rs[i] != null && std.objectHas(rs[i], key)], value);
  local starts = [p for p in indexes(sorted) if p == 0 || value(sorted[p]) != value(sorted[p - 1])];
  local first = { [value(sorted[p])]: sorted[p] for p in starts };
  [
    '%s[%d].%s: %s is also the %s of %s[%d], and a lookup finds only that one' % [d.file, sorted[p], key, value(sorted[p]), key, d.file, first[value(sorted[p])]]
    for p in indexes(sorted)
    if first[value(sorted[p])] != sorted[p]
  ];

// The problem of a value at path that names no record: ref says which, and given whether the
// record named the field f itself or was served its model's value.
local dangling(path, ref, value, given, f) =
  '%s: no record in %s has %s %s%s' % [
    path,
    data[ref.model].file,
    ref.field,
    std.toString(value),
    if given then '' else ", the model's own value, since the record names no " + f,
  ];

local problems(name) =
  local d = data[name];
  local rs = served[name];
  local refFields = std.objectFields(d.refs);
  // Once per file, not per record: an element of an array is evaluated once.
  local refSets = [keySet(d.refs[f].model, d.refs[f].field) for f in refFields];
  // The fields that name one record, and those that hold a list of them (petIds).
  local scalarRefs = [j for j in indexes(refFields) if !std.get(d.refs[refFields[j]], 'list', false)];
  local listRefs = [j for j in indexes(refFields) if std.get(d.refs[refFields[j]], 'list', false)];
  if !std.isArray(d.records) then ['%s: must be an array of records, got %s' % [d.file, std.type(d.records)]]
  else
    std.flattenArrays([
      local at = '%s[%d]' % [d.file, i];
      local r = d.records[i];
      if !std.isObject(r) then ['%s: a record must be an object, got %s' % [at, std.type(r)]]
      else
        [at + v[1:] for v in validate(d.schema, rs[i])]
        + undeclared(name, r, at)
        + [
          local f = refFields[j];
          dangling(at + '.' + f, d.refs[f], rs[i][f], std.objectHas(r, f), f)
          for j in scalarRefs
          if std.objectHas(rs[i], refFields[j]) && rs[i][refFields[j]] != null
             && !std.objectHas(refSets[j], std.toString(rs[i][refFields[j]]))
        ]
        + std.flattenArrays([
          local f = refFields[j];
          local v = rs[i][f];
          [
            dangling('%s.%s[%d]' % [at, f, e], d.refs[f], v[e], std.objectHas(r, f), f)
            for e in indexes(v)
            if v[e] != null && !std.objectHas(refSets[j], std.toString(v[e]))
          ]
          for j in listRefs
          if std.objectHas(rs[i], refFields[j]) && std.isArray(rs[i][refFields[j]])
        ])
      for i in indexes(d.records)
    ])
    + std.flattenArrays([duplicates(name, key) for key in d.keys]);

std.flattenArrays([problems(name) for name in std.objectFields(data)])
