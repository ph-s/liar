// The feed operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Book = import '../model/Book.libsonnet';
local http = import 'liar/http.libsonnet';

local rand = import 'liar/rand.libsonnet';

{
  '/feed': {
    // bookFeed
    GET(req):
      local responses = {
        '200': { status: 200, headers: { 'Content-Type': 'application/jsonl' }, stream: [
          {
            data: Book.new(),
          },
          {
            data: Book.new({}, rand.derive(0, 1)),
          },
          {
            data: Book.new({}, rand.derive(0, 2)),
          },
        ] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
