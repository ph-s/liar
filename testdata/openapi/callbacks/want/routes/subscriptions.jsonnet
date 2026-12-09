// The subscriptions operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Event = import '../model/Event.libsonnet';
local Subscription = import '../model/Subscription.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Subscription: schemaFiles.ignoring(import '../schema/Subscription.json', 'readOnly'),
};

{
  '/subscriptions': {
    // listSubscriptions
    GET(req):
      local responses = {
        '200': { status: 200, body: [Subscription.new(r) for r in store.rows('Subscription')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // subscribe: Subscribe to a topic
    POST(req):
      // compute and refuse run only on a body Subscription accepts; one that breaks it is answered '422' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Subscription') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Subscription.new(rec) },
        '422': http.empty(422),
      };
      // What the spec's callbacks send after a success, each to the URL its runtime expression
      // names in the request or the response; one whose URL names nothing is not sent.
      local callbacks(res) =
        local named = std.mapWithKey(function(k, v) if std.isNumber(v) then std.toString(v) else if std.isString(v) then v else null, {
          '$request.body#/callbackUrl': if std.isObject(req.body) then std.get(req.body, 'callbackUrl') else null,
          '$response.header.Location': std.get(std.get(res, 'headers', {}), 'Location'),
          '$response.body#/id': if std.isObject(std.get(res, 'body')) then std.get(std.get(res, 'body'), 'id') else null,
        });
        [c for c in [
          // created
          if named['$request.body#/callbackUrl'] != null then { url: named['$request.body#/callbackUrl'] + '/created', method: 'POST', body: Event.new({
            kind: 'subscription.created',
          }) },
          // stored
          if named['$request.body#/callbackUrl'] != null && named['$response.header.Location'] != null && named['$response.body#/id'] != null then { url: named['$request.body#/callbackUrl'] + named['$response.header.Location'] + '?id=' + named['$response.body#/id'], method: 'PUT', body: Subscription.new() },
        ] if c != null && url.isHttp(c.url)];
      local response = if refused != null then responses[refused] else responses['201'] { store: { Subscription: { [std.toString(rec.id)]: rec } }, send: callbacks(responses['201']) };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Subscription, invalid: '422', required: true },
      }, response),
  },
  '/subscriptions/{id}': {
    // getSubscription
    GET(req):
      local stored = store.get('Subscription', req.path.id);
      local found = if stored == null then null else Subscription.new(stored);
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
