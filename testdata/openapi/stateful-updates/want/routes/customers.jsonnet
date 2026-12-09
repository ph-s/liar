// The customers operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Customer = import '../model/Customer.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Customer: schemaFiles.ignoring(import '../schema/Customer.json', 'readOnly'),
  CustomerChange: import '../schema/CustomerChange.json',
};

{
  '/customers': {
    // listCustomers
    GET(req):
      local responses = {
        '200': { status: 200, body: [Customer.new(r) for r in store.rows('Customer')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // createCustomer
    POST(req):
      // compute and refuse run only on a body Customer accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: std.toString(store.nextId('Customer')) };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Customer.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['200'] { store: { Customer: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Customer, invalid: '400' },
      }, response),
  },
  '/customers/{customer}': {
    // getCustomer
    GET(req):
      local stored = store.get('Customer', req.path.customer);
      local found = if stored == null then null else Customer.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // updateCustomer
    POST(req):
      // compute and refuse run only on a body CustomerChange accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Customer', req.path.customer);
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Customer.new(rec) },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Customer: { [req.path.customer]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.CustomerChange, invalid: '404' },
      }, response),
  },
}
