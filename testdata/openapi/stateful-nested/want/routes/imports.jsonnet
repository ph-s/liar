// The imports operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local http = import 'liar/http.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  startImportBody: import '../schema/startImportBody.json',
};

{
  '/imports': {
    // startImport
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '201': { status: 201, headers: { Location: std.split(req.target, '?')[0] }, body: {
          state: 'running',
        } },
      };
      local response = responses['201'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.startImportBody, invalid: '400' },
      }, response),
  },
}
