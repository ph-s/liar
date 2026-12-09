// The orders operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local http = import 'liar/http.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  placeOrderBody: import '../schema/placeOrderBody.json',
};

{
  '/orders': {
    // placeOrder
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '202': http.empty(202),
      };
      // What the spec's callbacks send after a success, each to the URL its runtime expression
      // names in the request or the response; one whose URL names nothing is not sent.
      local callbacks(res) =
        local named = std.mapWithKey(function(k, v) if std.isNumber(v) then std.toString(v) else if std.isString(v) then v else null, {
          '$request.body#/callbackUrl': if std.isObject(req.body) then std.get(req.body, 'callbackUrl') else null,
        });
        [c for c in [
          // placed
          if named['$request.body#/callbackUrl'] != null then { url: named['$request.body#/callbackUrl'] + '/placed', method: 'POST', body: {
            kind: 'order.placed',
          } },
        ] if c != null && url.isHttp(c.url)];
      local response = responses['202'] { send: callbacks(responses['202']) };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.placeOrderBody, invalid: '400', required: true },
      }, response),
  },
}
