// The widgets operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Widget = import '../model/Widget.libsonnet';
local WidgetPage = import '../model/WidgetPage.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Widget: import '../schema/Widget.json',
};

{
  '/widgets': {
    // listWidgets
    GET(req):
      local page = api.page([Widget.new(r) for r in store.rows('Widget')], req, { default: null, offset: 'offset', size: 'limit', style: 'offset' });
      local responses = {
        '200': { status: 200, body: WidgetPage.new() + { items: page.items } + { total: page.total } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'offset', 'in': 'query', type: 'integer', schema: { minimum: 0, type: 'integer' }, invalid: '400' },
          { name: 'limit', 'in': 'query', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '400' },
        ],
      }, response),
    // addWidget
    POST(req):
      // compute and refuse run only on a body Widget accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields + (if 'id' in fields then {} else { id: store.nextId('Widget') });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Widget.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Widget: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Widget, invalid: '400' },
      }, response),
  },
  '/widgets/{widgetId}': {
    // getWidget
    GET(req):
      local stored = store.get('Widget', req.path.widgetId);
      local found = if stored == null then null else Widget.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'widgetId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
