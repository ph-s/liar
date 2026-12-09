// The stats operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local http = import 'liar/http.libsonnet';
local rand = import 'liar/rand.libsonnet';

{
  '/stats': {
    // getStats
    // TODO(liar): use from and to in this answer.
    // TODO(liar): use the X-Region header in this answer.
    GET(req):
      local responses = {
        '200': { status: 200, body: {
          count: rand.between(rand.derive(0, 1), 1, 1000),
        } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
