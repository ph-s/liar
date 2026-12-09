// The limes operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Lime = import '../model/Lime.libsonnet';
local Problem = import '../model/Problem.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Lime: import '../schema/Lime.json',
};

{
  '/limes': {
    // listLimes
    GET(req):
      local responses = {
        '200': { status: 200, body: [Lime.new(r) for r in store.rows('Lime')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addLime
    POST(req):
      // compute and refuse run only on a body Lime accepts; one that breaks it is answered '409' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local found = if 'code' in fields then store.get('Lime', std.toString(fields.code)) else null;
      local proposed = fields + (if 'code' in fields then {} else { code: std.toString(store.nextId('Lime')) });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.code)) }, body: Lime.new(rec) },
        '409': { status: 409, body: Problem.new() },
      };
      local response = if found != null then responses['409'] else if refused != null then responses[refused] else responses['201'] { store: { Lime: { [std.toString(rec.code)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Lime, invalid: '409' },
      }, response),
  },
  '/limes/{code}': {
    // getLime
    GET(req):
      local stored = store.get('Lime', req.path.code);
      local found = if stored == null then null else Lime.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
