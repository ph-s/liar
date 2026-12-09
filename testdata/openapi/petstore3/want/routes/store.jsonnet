// The store operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Order = import '../model/Order.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Order: import '../schema/Order.json',
};

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Order.json.
  Order: [Order.new(r) for r in import '../data/Order.json'],
};

{
  '/store/inventory': {
    // getInventory: Returns pet inventories by status.
    GET(req):
      local responses = {
        '200': { status: 200, body: {
          additionalProp1: rand.between(rand.derive(0, 1), 1, 1000),
        } },
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/store/order': {
    // placeOrder: Place an order for a pet.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '200': { status: 200, body: Order.new(if std.isObject(req.body) then req.body else {}) },
        '400': http.empty(400),
        '422': http.empty(422),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Order, invalid: '400', nonJson: true },
      }, response),
  },
  '/store/order/{orderId}': {
    // getOrderById: Find purchase order by ID.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    GET(req):
      local found = std.get(api.index(records.Order, 'id'), req.path.orderId);
      local responses = {
        '200': { status: 200, body: found },
        '400': http.empty(400),
        '404': http.empty(404),
        default: http.empty(500),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'orderId', 'in': 'path', type: 'integer', schema: { format: 'int64', type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // deleteOrder: Delete purchase order by identifier.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    DELETE(req):
      local responses = {
        '200': http.empty(200),
        '400': http.empty(400),
        '404': http.empty(404),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'orderId', 'in': 'path', type: 'integer', schema: { format: 'int64', type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
