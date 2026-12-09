// The editions operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Edition = import '../model/Edition.libsonnet';
local http = import 'liar/http.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Edition: schemaFiles.of('Edition'),
};

{
  '/editions': {
    // addEdition
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '201': { status: 201, body: Edition.new(if std.isObject(req.body) then req.body else {}) },
        '422': http.empty(422),
      };
      local response = responses['201'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Edition, invalid: '422', required: true },
      }, response),
  },
}
