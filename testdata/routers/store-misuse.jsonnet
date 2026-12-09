// Routes that call the store natives wrongly, each in one way the natives refuse.
{
  store:: { notes: {} },

  '/name': {
    GET: { body: std.native('store')(1) },
  },
  '/key': {
    GET: { body: std.native('store.get')('notes', 1) },
  },
  '/undeclared': {
    GET: { body: std.native('store.rows')('nope') },
  },
}
