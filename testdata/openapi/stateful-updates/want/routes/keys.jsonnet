// The keys operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Key = import '../model/Key.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Key: import '../schema/Key.json',
};

{
  '/keys': {
    // listKeys
    GET(req):
      local responses = {
        '200': { status: 200, body: [Key.new(r) for r in store.rows('Key')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/keys/{name}': {
    // getKey
    GET(req):
      local stored = store.get('Key', req.path.name);
      local found = if stored == null then null else Key.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // putKey
    PUT(req):
      // compute and refuse run only on a body Key accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Key', req.path.name);
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = if found == null then if found == null then fields { name: req.path.name } else fields else if found == null then fields { name: req.path.name } else fields + { [k]: found[k] for k in ['name'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Key.new(rec) },
        '201': { status: 201, headers: { Location: std.split(req.target, '?')[0] }, body: Key.new(rec) },
      };
      local response = if refused != null then responses[refused] else if found == null then responses['201'] { store: { Key: { [req.path.name]: rec } } } else responses['200'] { store: { Key: { [req.path.name]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Key, invalid: '400', required: true },
      }, response),
    // deleteKey
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Key', req.path.name);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['204'] { store: { Key: { [req.path.name]: null } } };
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
