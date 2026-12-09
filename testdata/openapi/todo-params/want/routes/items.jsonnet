// The items operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Item = import '../model/Item.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Item: schemaFiles.ignoring(import '../schema/Item.json', 'readOnly'),
};

{
  '/items': {
    // listItems
    // TODO(liar): use q and since_page in this answer.
    GET(req):
      local rows = api.filter([Item.new(r) for r in store.rows('Item')], req, 'color');
      local page = api.page(rows, req, { default: null, offset: 'offset', size: 'limit', style: 'offset' });
      local responses = {
        '200': { status: 200, body: page.items },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'limit', 'in': 'query', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '400' },
          { name: 'offset', 'in': 'query', type: 'integer', schema: { minimum: 0, type: 'integer' }, invalid: '400' },
        ],
      }, response),
    // addItem
    // TODO(liar): use dry_run in this answer.
    POST(req):
      // compute and refuse run only on a body Item accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Item') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Item.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Item: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'dry_run', 'in': 'query', type: 'boolean', schema: { type: 'boolean' }, invalid: '400' },
        ],
        requestBody: { schema: schemas.Item, invalid: '400' },
      }, response),
  },
  '/items/{id}': {
    // getItem
    // TODO(liar): use expand in this answer.
    GET(req):
      local stored = store.get('Item', req.path.id);
      local found = if stored == null then null else Item.new(stored);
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
