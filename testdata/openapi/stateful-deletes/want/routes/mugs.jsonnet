// The mugs operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Mug = import '../model/Mug.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Mug: schemaFiles.ignoring(import '../schema/Mug.json', 'readOnly'),
};

{
  '/mugs': {
    // listMugs
    GET(req):
      local responses = {
        '200': { status: 200, body: [Mug.new(r) for r in store.rows('Mug')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addMug
    POST(req):
      // compute and refuse run only on a body Mug accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Mug') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Mug.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Mug: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Mug, invalid: '400' },
      }, response),
  },
  '/mugs/{mugId}': {
    // getMug
    GET(req):
      local stored = store.get('Mug', req.path.mugId);
      local found = if stored == null then null else Mug.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'mugId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // deleteMug
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Mug', req.path.mugId);
      local refused = refuse(found);
      local responses = {
        '200': { status: 200, body: Mug.new(found) },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Mug: { [req.path.mugId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'mugId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
