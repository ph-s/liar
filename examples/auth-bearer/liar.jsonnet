// Bearer tokens and scopes: the 401/403 split. A token is an opaque string
// looked up in data/tokens.json, and each route names the scope it needs, so a
// scope check is one more branch returning one more envelope.
//
// POST /orders answers 201 with the order it would create and keeps nothing:
// the route returns no `store`, so a GET afterwards lists the same two orders.
// That keeps the example about who may write, not what a write does.
//
// Every response is the router's own, 401 and 403 included, so none carries an
// Liar marker. A method no route declares, DELETE /orders, is liar's own 405,
// which does.

local orders = import 'data/orders.json';
local tokens = import 'data/tokens.json';
local auth = import 'lib/auth.libsonnet';

{
  '/health': {
    GET: { body: { ok: true } },
  },

  // Catalogue: one token per scope level, so every branch below is reachable
  // from curl.
  '/tokens': {
    GET: { body: tokens },
  },

  '/orders': {
    GET(req): auth.guard(tokens, req, 'orders:read', function(t) {
      body: { principal: t.principal, orders: orders },
    }),
    POST(req): auth.guard(tokens, req, 'orders:write', function(t) {
      status: 201,
      headers: { Location: '/orders/ord_3003' },
      body: { id: 'ord_3003', created_by: t.principal },
    }),
  },

  '/admin/stats': {
    GET(req): auth.guard(tokens, req, 'admin', function(t) {
      body: { principal: t.principal, users: 2, orders: std.length(orders) },
    }),
  },
}
