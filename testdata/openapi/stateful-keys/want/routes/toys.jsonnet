// The toys operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Toy = import '../model/Toy.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Toy: schemaFiles.ignoring(import '../schema/Toy.json', 'readOnly'),
};

{
  '/toys': {
    // listToys
    GET(req):
      local responses = {
        '200': { status: 200, body: [Toy.new(r) for r in store.rows('Toy')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addToy
    POST(req):
      // compute and refuse run only on a body Toy accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Toy') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Toy.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Toy: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Toy, invalid: '400' },
      }, response),
  },
  '/toys/{toyId}': {
    // getToy
    GET(req):
      local stored = store.get('Toy', req.path.toyId);
      local found = if stored == null then null else Toy.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'toyId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // deleteToy
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Toy', req.path.toyId);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['204'] { store: { Toy: { [req.path.toyId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'toyId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
