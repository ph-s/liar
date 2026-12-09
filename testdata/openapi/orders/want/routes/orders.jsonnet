// The orders operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local schemaFiles = import '../lib/schemas.libsonnet';
local Order = import '../model/Order.libsonnet';
local OrderList = import '../model/OrderList.libsonnet';
local OrderSummary = import '../model/OrderSummary.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local time = import 'liar/time.libsonnet';
local url = import 'liar/url.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  OrderCreate: schemaFiles.of('OrderCreate'),
  OrderUpdate: schemaFiles.of('OrderUpdate'),
};

{
  '/orders': {
    // listOrders: List orders
    GET(req):
      local rows = api.sort(api.filter([Order.new(r) for r in store.rows('Order')], req, ['status', 'customer_id']), req, { default: '-placed_at', key: 'id', param: 'sort' });
      local page = api.page(rows, req, { default: 20, offset: 'offset', size: 'limit', style: 'offset' });
      local responses = {
        '200': { status: 200, body: OrderList.new() + { items: page.items } + { limit: page.size } + { offset: page.offset } + { total: page.total } },
        '400': errors.at(400, 'A query parameter is invalid.'),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'limit', 'in': 'query', type: 'integer', schema: { default: 20, maximum: 100, minimum: 1, type: 'integer' }, invalid: '400' },
          { name: 'offset', 'in': 'query', type: 'integer', schema: { default: 0, minimum: 0, type: 'integer' }, invalid: '400' },
          { name: 'status', 'in': 'query', schema: { '$ref': 'OrderStatus.json' } + { '$defs': { 'OrderStatus.json': import '../schema/OrderStatus.json' } }, invalid: '400' },
          { name: 'customer_id', 'in': 'query', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '400' },
          { name: 'sort', 'in': 'query', schema: { default: '-placed_at', enum: ['placed_at', '-placed_at', 'total_cents', '-total_cents', 'customer_id', '-customer_id', 'id', '-id'], type: 'string' }, invalid: '400' },
        ],
      }, response),
    // createOrder: Place an order
    POST(req):
      // compute and refuse run only on a body OrderCreate accepts; one that breaks it is answered '400' first.
      // TODO(liar): set lines[].unit_price_cents, status and total_cents here.
      local compute(rec) = rec;
      // TODO(liar): when the body names a customer or a product that does not exist, return '422'.
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.foldl(std.objectRemoveKey, ['id', 'placed_at', 'total_cents'], req.body) else {};
      local now = time.now();
      local drawn = fields { id: store.nextId('Order'), placed_at: now };
      local base = drawn.id;
      // What the body leaves out below the top, filled in so the record stored is valid.
      local proposed = drawn
                       + (if 'lines' in drawn then {
                            lines: if !std.isArray(drawn.lines) then drawn.lines else [
                              local item = drawn.lines[i];
                              if !std.isObject(item) then item else
                                item
                                + (if 'unit_price_cents' in item then {} else { unit_price_cents: local seed = rand.derive(rand.derive(base, 1), i + 1); rand.between(seed, 1, 1000) })
                              for i in std.range(0, std.length(drawn.lines) - 1)
                            ],
                          } else {});
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Order.new(rec) },
        '400': errors.at(400, 'The body is not valid JSON, or breaks `OrderCreate`.'),
        '422': errors.at(422, 'The body names a customer or a product that does not exist.'),
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Order: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.OrderCreate, invalid: '400', required: true },
      }, response),
  },
  '/orders/summary': {
    // getOrderSummary: Count orders and revenue
    // TODO(liar): use customer_id in this answer.
    GET(req):
      local responses = {
        '200': { status: 200, body: OrderSummary.new() },
        '400': errors.at(400, 'A query parameter is invalid.'),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'customer_id', 'in': 'query', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '400' },
        ],
      }, response),
  },
  '/orders/{orderId}': {
    // getOrder: Get an order
    GET(req):
      local stored = store.get('Order', req.path.orderId);
      local found = if stored == null then null else Order.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': errors.at(404, 'No order has this id.'),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'orderId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // updateOrder: Change an order's status
    PATCH(req):
      // compute and refuse run only on a body OrderUpdate accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Order', req.path.orderId);
      local fields = if std.isObject(req.body) then std.foldl(std.objectRemoveKey, ['id', 'placed_at', 'total_cents'], req.body) else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['id', 'placed_at', 'total_cents'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Order.new(rec) },
        '400': errors.at(400, 'The body is not valid JSON, or breaks `OrderUpdate`.'),
        '404': errors.at(404, 'No order has this id.'),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Order: { [req.path.orderId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'orderId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.OrderUpdate, invalid: '400', required: true },
      }, response),
  },
}
