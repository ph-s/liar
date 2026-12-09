// The me operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Owner = import '../model/Owner.libsonnet';
local http = import 'liar/http.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Owner: schemaFiles.ignoring(import '../schema/Owner.json', 'readOnly'),
};

{
  '/me': {
    // getMe
    GET(req):
      local responses = {
        '200': { status: 200, body: Owner.new() },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // updateMe
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    PATCH(req):
      local responses = {
        '200': { status: 200, body: Owner.new(if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {}) },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Owner, invalid: '400' },
      }, response),
  },
}
