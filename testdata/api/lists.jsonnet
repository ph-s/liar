// The same rows as a static document and as a stored collection, each listed
// with a filter on every field, so a test can hold the two paths to one answer.
// The keys are 1 to 5, so the stored collection's key order is the array's.
local api = import 'liar/api.libsonnet';

local rows = [
  { id: 1, code: '02', n: 2, flag: true, tag: 'a', tags: ['a', 2], price: 9.5 },
  { id: 2, code: 2, n: 0, flag: false, tag: 'true', tags: [{ name: 'b', n: 2 }], price: 9 },
  { id: 3, code: '2', n: -5, flag: 'false', tag: { x: 1 }, tags: [[2]], price: '9.5' },
  { id: 4, n: 2, tags: [] },
  { id: 5, code: 0, n: '-5', flag: true, tag: 'a', price: 0.5 },
];

local static = { rows: rows, key: 'id' };
local stored = api.stored('rows');

{
  store:: { rows: api.index(rows, 'id') },
} + {
  ['/static/' + f]: api.list(static, f)
  for f in ['code', 'n', 'flag', 'tag', 'tags', 'price']
} + {
  ['/stored/' + f]: api.list(stored, f)
  for f in ['code', 'n', 'flag', 'tag', 'tags', 'price']
}
