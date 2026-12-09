// The catalogue operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Product = import '../model/Product.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Product.json.
  Product: [Product.new(r) for r in import '../data/Product.json'],
};

{
  '/products': {
    // get_products
    GET(req):
      local responses = {
        '200': { status: 200, body: api.filter(records.Product, req, 'category') },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/products/{productId}': {
    // get_products_productId
    GET(req):
      local found = std.get(api.index(records.Product, 'id'), req.path.productId);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
