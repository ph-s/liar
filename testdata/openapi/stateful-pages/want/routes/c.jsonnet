// The c operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Row = import '../model/Row.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Row: schemaFiles.ignoring(import '../schema/Row.json', 'readOnly'),
};

{
  '/c': {
    // listC
    GET(req):
      local page = api.page([Row.new(r) for r in store.rows('Row')], req, { base: 0, default: 2, page: 'page', size: 'size', style: 'page' });
      local responses = {
        '200': { status: 200, body: {
          content: [Row.new({}, rand.derive(0, 1))],
          number: rand.between(rand.derive(0, 2), 1, 1000),
          page: rand.between(rand.derive(0, 3), 1, 1000),
          size: rand.between(rand.derive(0, 4), 1, 1000),
          totalElements: rand.between(rand.derive(0, 5), 1, 1000),
        } + { content: page.items } + { page: page.page } + { size: page.size } + { totalElements: page.total } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'page', 'in': 'query', type: 'integer', schema: { minimum: 0, type: 'integer' }, invalid: '400' },
          { name: 'size', 'in': 'query', type: 'integer', schema: { default: 2, type: 'integer' }, invalid: '400' },
        ],
      }, response),
    // addC
    POST(req):
      // compute and refuse run only on a body Row accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Row') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Row.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Row: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Row, invalid: '400' },
      }, response),
  },
  '/c/{id}': {
    // get_c_id
    GET(req):
      local stored = store.get('Row', req.path.id);
      local found = if stored == null then null else Row.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'id', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
