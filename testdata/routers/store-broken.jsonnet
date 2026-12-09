// The initial store imports a file that is not there. The routes still load:
// a route that never reads req.store keeps serving, and one that does fails with
// the import's own error.
{
  store:: { users: import 'no-such-data.json' },
  '/plain': { GET: { body: { ok: true } } },
  '/users': { GET(req): { body: req.store.users } },
}
