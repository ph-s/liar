// Routes that read the two things a route evaluation carries of its own, the
// written data and the trace, so a test can show neither outlives the call.
{
  store:: { notes: { a: { text: 'first' } } },
  // Evaluated outside any route call, where there is no written data to read.
  checks:: [std.toString(std.native('store')('notes'))],

  '/notes': {
    GET(req): { body: std.trace('read notes', std.objectFields(req.store)) },
  },
  '/direct': {
    GET: { body: std.native('store')('notes') },
  },
  '/broken': {
    GET(req): { body: error 'the route itself' },
  },
}
