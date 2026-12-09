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

local Bird = import '../model/Bird.libsonnet';
local Card = import '../model/Card.libsonnet';
local Customer = import '../model/Customer.libsonnet';
local Doc = import '../model/Doc.libsonnet';
local Key = import '../model/Key.libsonnet';
local Note = import '../model/Note.libsonnet';
local Tag = import '../model/Tag.libsonnet';

// Each model a record can hold: the fields it declares, or null where its schema allows
// fields it does not name or rejects them itself, and its fields that hold another model's
// record or a list of them, or an inline object, described the same way.
local models = {
  Bird: { fields: ['id', 'name'], nested: {} },
  Card: { fields: ['id', 'labels', 'title'], nested: {} },
  Customer: { fields: ['email', 'id', 'name'], nested: {} },
  Doc: { fields: ['body', 'id', 'title'], nested: {} },
  Key: { fields: ['name', 'value'], nested: {} },
  Note: { fields: ['id', 'pinned', 'text'], nested: {} },
  Tag: { fields: ['hidden', 'id', 'label'], nested: {} },
};

// Each data/ file: its records, how a route serves one, its schema, the fields a lookup
// finds a record by, and the fields that name a record, or a list of them.
local data = {
  Bird: {
    file: 'data/Bird.json',
    records: import '../data/Bird.json',
    new: Bird.new,
    schema: import '../schema/Bird.json',
    keys: ['id'],
    refs: {},
  },
  Card: {
    file: 'data/Card.json',
    records: import '../data/Card.json',
    new: Card.new,
    schema: import '../schema/Card.json',
    keys: ['id'],
    refs: {},
  },
  Customer: {
    file: 'data/Customer.json',
    records: import '../data/Customer.json',
    new: Customer.new,
    schema: import '../schema/Customer.json',
    keys: ['id'],
    refs: {},
  },
  Doc: {
    file: 'data/Doc.json',
    records: import '../data/Doc.json',
    new: Doc.new,
    schema: import '../schema/Doc.json',
    keys: ['id'],
    refs: {},
  },
  Key: {
    file: 'data/Key.json',
    records: import '../data/Key.json',
    new: Key.new,
    schema: import '../schema/Key.json',
    keys: ['name'],
    refs: {},
  },
  Note: {
    file: 'data/Note.json',
    records: import '../data/Note.json',
    new: Note.new,
    schema: import '../schema/Note.json',
    keys: ['id'],
    refs: {},
  },
  Tag: {
    file: 'data/Tag.json',
    records: import '../data/Tag.json',
    new: Tag.new,
    schema: import '../schema/Tag.json',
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
