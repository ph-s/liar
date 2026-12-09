// The figs operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Fig = import '../model/Fig.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Fig: schemaFiles.ignoring(import '../schema/Fig.json', 'readOnly'),
};

{
  '/figs': {
    // listFigs
    GET(req):
      local responses = {
        '200': { status: 200, body: [Fig.new(r) for r in store.rows('Fig')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addFig
    POST(req):
      // compute and refuse run only on a body Fig accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Fig') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '202': { status: 202, body: {
          id: rand.between(rand.derive(0, 1), 1, 1000),
          status: 'queued',
        } + { id: rec.id } },
      };
      local response = if refused != null then responses[refused] else responses['202'] { store: { Fig: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Fig, invalid: '400' },
      }, response),
  },
  '/figs/{figId}': {
    // getFig
    GET(req):
      local stored = store.get('Fig', req.path.figId);
      local found = if stored == null then null else Fig.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'figId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
