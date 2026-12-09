// The health operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local http = import 'liar/http.libsonnet';

{
  '/health': {
    // get_health
    GET(req):
      local responses = {
        '200': { status: 200, headers: { 'Content-Type': 'text/plain' }, body: 'ok' },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
