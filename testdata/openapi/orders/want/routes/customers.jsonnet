// The customers operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local Customer = import '../model/Customer.libsonnet';
local CustomerList = import '../model/CustomerList.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Customer.json.
  Customer: [Customer.new(r) for r in import '../data/Customer.json'],
};

{
  '/customers': {
    // listCustomers: List customers
    GET(req):
      local rows = api.filter(records.Customer, req, ['tier', 'country']);
      local page = api.page(rows, req, { default: 20, offset: 'offset', size: 'limit', style: 'offset' });
      local responses = {
        '200': { status: 200, body: CustomerList.new() + { items: page.items } + { limit: page.size } + { offset: page.offset } + { total: page.total } },
        '400': errors.at(400, 'A query parameter is invalid.'),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'limit', 'in': 'query', type: 'integer', schema: { default: 20, maximum: 100, minimum: 1, type: 'integer' }, invalid: '400' },
          { name: 'offset', 'in': 'query', type: 'integer', schema: { default: 0, minimum: 0, type: 'integer' }, invalid: '400' },
          { name: 'tier', 'in': 'query', schema: { '$ref': 'Tier.json' } + { '$defs': { 'Tier.json': import '../schema/Tier.json' } }, invalid: '400' },
          { name: 'country', 'in': 'query', schema: { pattern: '^[A-Z]{2}$', type: 'string' }, invalid: '400' },
        ],
      }, response),
  },
  '/customers/{customerId}': {
    // getCustomer: Get a customer
    GET(req):
      local found = std.get(api.index(records.Customer, 'id'), req.path.customerId);
      local responses = {
        '200': { status: 200, body: found },
        '404': errors.at(404, 'No customer has this id.'),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'customerId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
