// The animals operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Creature = import '../model/Creature.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Creature: schemaFiles.ignoring(import '../schema/Creature.json', 'readOnly'),
};

{
  '/animals': {
    // listAnimals
    GET(req):
      local responses = {
        '200': { status: 200, body: [Creature.new(r) for r in store.rows('Creature')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addAnimal
    POST(req):
      // compute and refuse run only on a body Creature accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Creature') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Creature.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Creature: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Creature, invalid: '400' },
      }, response),
  },
  '/animals/{animalId}': {
    // getAnimal
    GET(req):
      local stored = store.get('Creature', req.path.animalId);
      local found = if stored == null then null else Creature.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'animalId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // deleteAnimal
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Creature', req.path.animalId);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['204'] { store: { Creature: { [req.path.animalId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'animalId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
