// The products operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local Product = import '../model/Product.libsonnet';
local ProductList = import '../model/ProductList.libsonnet';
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
    // listProducts: List products
    GET(req):
      local rows = api.filter(records.Product, req, 'category');
      local page = api.page(rows, req, { default: 20, offset: 'offset', size: 'limit', style: 'offset' });
      local responses = {
        '200': { status: 200, body: ProductList.new() + { items: page.items } + { limit: page.size } + { offset: page.offset } + { total: page.total } },
        '400': errors.at(400, 'A query parameter is invalid.'),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'limit', 'in': 'query', type: 'integer', schema: { default: 20, maximum: 100, minimum: 1, type: 'integer' }, invalid: '400' },
          { name: 'offset', 'in': 'query', type: 'integer', schema: { default: 0, minimum: 0, type: 'integer' }, invalid: '400' },
          { name: 'category', 'in': 'query', schema: { '$ref': 'Category.json' } + { '$defs': { 'Category.json': import '../schema/Category.json' } }, invalid: '400' },
        ],
      }, response),
  },
  '/products/{productId}': {
    // getProduct: Get a product
    GET(req):
      local found = std.get(api.index(records.Product, 'id'), req.path.productId);
      local responses = {
        '200': { status: 200, body: found },
        '404': errors.at(404, 'No product has this id.'),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'productId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
