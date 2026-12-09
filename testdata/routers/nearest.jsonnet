// A table for the patterns a 404 names as nearest. In the order Lookup tries
// them: /users/me, /users/{id}/posts, /users/{id}, /files/{path...}, /health,
// /orders, /users: the order a tie between two equally near patterns keeps.
{
  '/users': { GET: { body: [] } },
  '/users/me': { GET: { body: 'me' } },
  '/users/{id}': { GET(req): { body: req.path.id }, DELETE: { status: 204, body: null } },
  '/users/{id}/posts': { GET: { body: [] } },
  '/orders': { GET: { body: [] }, POST(req): { status: 201, body: req.body } },
  '/files/{path...}': { GET(req): { body: req.path.path } },
  '/health': { GET: { body: { ok: true } } },
}
