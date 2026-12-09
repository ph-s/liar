// The dog operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Dog = import '../model/Dog.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Dog: schemaFiles.ignoring(import '../schema/Dog.json', 'readOnly'),
};

{
  '/dog': {
    // listDogs
    GET(req):
      local responses = {
        '200': { status: 200, body: [Dog.new(r) for r in store.rows('Dog')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addDog
    POST(req):
      // compute and refuse run only on a body Dog accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Dog') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Dog.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['200'] { store: { Dog: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Dog, invalid: '400' },
      }, response),
  },
  '/dog/{dogId}': {
    // getDog
    GET(req):
      local stored = store.get('Dog', req.path.dogId);
      local found = if stored == null then null else Dog.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'dogId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // deleteDog
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Dog', req.path.dogId);
      local refused = refuse(found);
      local responses = {
        '200': http.empty(200),
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Dog: { [req.path.dogId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'dogId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
