// The exports operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local http = import 'liar/http.libsonnet';
local rand = import 'liar/rand.libsonnet';

{
  '/exports': {
    // startExport
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '202': http.empty(202, { Location: 'Location-' + rand.between(rand.derive(0, 1), 1, 1000) }),
      };
      local response = responses['202'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
