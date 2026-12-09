// The pets operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Animal = import '../model/Animal.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local time = import 'liar/time.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  ChangeAnimal: import '../schema/ChangeAnimal.json',
  CreateAnimal: import '../schema/CreateAnimal.json',
};

{
  '/pets': {
    // listPets
    GET(req):
      local responses = {
        '200': { status: 200, body: api.filter([Animal.new(r) for r in store.rows('Animal')], req, 'status') },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'status', 'in': 'query', schema: { enum: ['available', 'sold'], type: 'string' }, invalid: '400' },
        ],
      }, response),
    // addPet
    POST(req):
      // compute and refuse run only on a body CreateAnimal accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.foldl(std.objectRemoveKey, ['createdAt', 'id'], req.body) else {};
      local now = time.now();
      local proposed = { status: 'available' } + fields + { id: store.nextId('Animal'), createdAt: now };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Animal.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Animal: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.CreateAnimal, invalid: '400', required: true },
      }, response),
  },
  '/pets/{petId}': {
    // getPet
    GET(req):
      local stored = store.get('Animal', req.path.petId);
      local found = if stored == null then null else Animal.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'petId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // updatePet
    PATCH(req):
      // compute and refuse run only on a body ChangeAnimal accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Animal', req.path.petId);
      local fields = if std.isObject(req.body) then { [k]: req.body[k] for k in std.objectFields(req.body) if !std.member(['createdAt', 'id'], k) && !(std.member(['name'], k) && req.body[k] == null) } else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['createdAt', 'id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Animal.new(rec) },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Animal: { [req.path.petId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'petId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.ChangeAnimal, invalid: '404' },
      }, response),
  },
}
