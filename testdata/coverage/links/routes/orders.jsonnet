// The orders operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Order = import '../model/Order.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  NewOrder: import '../schema/NewOrder.json',
};

{
  '/orders': {
    // listOrders
    GET(req):
      local responses = {
        '200': { status: 200, body: [Order.new(r) for r in store.rows('Order')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // createOrder
    POST(req):
      // compute and refuse run only on a body NewOrder accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Order') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Order.new(rec) },
        '400': http.empty(400),
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Order: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.NewOrder, invalid: '400', required: true },
      }, response),
  },
  '/orders/{orderId}': {
    // getOrder
    GET(req):
      local stored = store.get('Order', req.path.orderId);
      local found = if stored == null then null else Order.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'orderId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
