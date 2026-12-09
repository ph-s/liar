// The combinators over small documents: rows, and the property that
// identifies one.
local api = import 'liar/api.libsonnet';

local users = {
  key: 'id',
  rows: [
    { id: 1, name: 'Al', tier: 'gold', active: true },
    { id: 2, name: 'Bob', tier: 'free', active: false },
    { id: 3, name: 'Cy', tier: 'gold', active: true },
    { id: 'u-4', name: 'Di', tier: 'free', active: true },
  ],
};

// Rows that do not all carry the field a list filters on: an optional property.
local sparse = {
  key: 'id',
  rows: [{ id: 1, role: 'buyer' }, { id: 2 }, { id: 3, role: 'buyer' }, { id: 4, role: 'user', vip: true }],
};

// A document with no key: listable, but `one` cannot find a row in it.
local lines = { rows: [{ qty: 1 }, { qty: 2 }, { qty: 3 }] };

// A key that names more than one property.
local composite = { key: ['orderId', 'sku'], rows: [] };

{
  '/users': api.list(users),
  '/users/filtered': api.list(users, 'tier'),
  '/users/active': api.list(users, 'active'),
  '/sparse': api.list(sparse, 'role'),
  '/sparse/vip': api.list(sparse, 'vip'),
  '/filtered-rows': { GET(req): { body: api.filter(users.rows, req, 'tier') } },
  '/users/by-id': api.list(users, 'id'),
  '/users/{id}': api.one(users),
  '/users/by/{userId}': api.one(users, param='userId'),
  '/lines': api.list(lines),
  '/lines/{id}': api.one(lines),
  '/composite/{id}': api.one(composite),
  // A handler that composes its own list from the page: the 400 when a number
  // is malformed, else the body list answers.
  '/paged': {
    GET(req):
      local p = api.page(std.range(1, 5), req);
      if p.invalid != null then p.invalid
      else { body: { total: p.total, limit: p.size, offset: p.offset, items: p.items } },
  },
  '/index': { GET(req): { body: api.index(users.rows, 'name') } },
}
