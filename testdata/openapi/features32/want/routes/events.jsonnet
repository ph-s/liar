// The events operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Book = import '../model/Book.libsonnet';
local http = import 'liar/http.libsonnet';

local rand = import 'liar/rand.libsonnet';

{
  '/events': {
    // bookEvents
    GET(req):
      local responses = {
        '200': { status: 200, headers: { 'Content-Type': 'text/event-stream' }, stream: [
          {
            data: std.manifestJsonMinified(Book.new({}, rand.derive(0, 1))),
            event: 'changed',
            id: 'id-' + rand.between(rand.derive(0, 3), 1, 1000),
            retry: rand.between(rand.derive(0, 4), 1000, 5000),
          },
          {
            data: std.manifestJsonMinified(Book.new({}, rand.derive(rand.derive(0, 1), 1))),
            event: 'changed',
            id: 'id-' + rand.between(rand.derive(rand.derive(0, 1), 3), 1, 1000),
            retry: rand.between(rand.derive(rand.derive(0, 1), 4), 1000, 5000),
          },
          {
            data: std.manifestJsonMinified(Book.new({}, rand.derive(rand.derive(0, 2), 1))),
            event: 'changed',
            id: 'id-' + rand.between(rand.derive(rand.derive(0, 2), 3), 1, 1000),
            retry: rand.between(rand.derive(rand.derive(0, 2), 4), 1000, 5000),
          },
        ] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
