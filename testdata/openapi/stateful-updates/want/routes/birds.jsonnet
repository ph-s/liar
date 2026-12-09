// The birds operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Bird = import '../model/Bird.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Bird: import '../schema/Bird.json',
};

{
  '/birds': {
    // addBird
    POST(req):
      // compute and refuse run only on a body Bird accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields + (if 'id' in fields then {} else { id: store.nextId('Bird') });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Bird.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['200'] { store: { Bird: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Bird, invalid: '400', required: true },
      }, response),
    // updateBird
    PUT(req):
      // compute and refuse run only on a body Bird accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local found = if 'id' in fields then store.get('Bird', std.toString(fields.id)) else null;
      local proposed = if found == null then fields else fields + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Bird.new(rec) },
        '404': http.empty(404),
      };
      local response = if 'id' in fields && found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: if found == null then {} else { Bird: { [std.toString(found.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Bird, invalid: '404', required: true },
      }, response),
  },
  '/birds/all': {
    // listBirds
    GET(req):
      local responses = {
        '200': { status: 200, body: [Bird.new(r) for r in store.rows('Bird')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/birds/{birdId}': {
    // getBird
    GET(req):
      local stored = store.get('Bird', req.path.birdId);
      local found = if stored == null then null else Bird.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'birdId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
