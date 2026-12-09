// The orders operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Order = import '../model/Order.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Order: schemaFiles.ignoring(import '../schema/Order.json', 'readOnly'),
};

{
  '/orders': {
    // listOrders
    GET(req):
      local responses = {
        '200': { status: 200, headers: { 'Content-Type': 'application/hal+json' }, body: {
          _embedded: {
            orders: [Order.new({}, rand.derive(rand.derive(0, 1), 1))],
          },
          _links: {
            'self': {
              href: 'href-' + rand.between(rand.derive(rand.derive(rand.derive(0, 2), 1), 1), 1, 1000),
            },
          },
        } + { _embedded+: { orders: [Order.new(r) for r in store.rows('Order')] } } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addOrder
    POST(req):
      // compute and refuse run only on a body Order accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Order') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { 'Content-Type': 'application/hal+json', Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Order.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Order: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Order, invalid: '400' },
      }, response),
  },
  '/orders/{orderId}': {
    // getOrder
    GET(req):
      local stored = store.get('Order', req.path.orderId);
      local found = if stored == null then null else Order.new(stored);
      local responses = {
        '200': { status: 200, headers: { 'Content-Type': 'application/hal+json' }, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'orderId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // deleteOrder
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Order', req.path.orderId);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['204'] { store: { Order: { [req.path.orderId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'orderId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
