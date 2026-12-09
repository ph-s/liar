// The pears operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Pear = import '../model/Pear.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Pear: schemaFiles.ignoring(import '../schema/Pear.json', 'readOnly'),
};

{
  '/pears': {
    // listPears
    GET(req):
      local responses = {
        '200': { status: 200, body: [Pear.new(r) for r in store.rows('Pear')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addPear
    POST(req):
      // compute and refuse run only on a body Pear accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Pear') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Pear.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['200'] { store: { Pear: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Pear, invalid: '400' },
      }, response),
  },
  '/pears/{pearId}': {
    // getPear
    GET(req):
      local stored = store.get('Pear', req.path.pearId);
      local found = if stored == null then null else Pear.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'pearId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
