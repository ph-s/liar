// /users/me must win over /users/{id} for GET /users/me.
{
  '/users/{id}': { GET(req): { body: { matched: 'param', id: req.path.id } } },
  '/users/me': { GET: { body: { matched: 'literal' } } },
  '/files/{path...}': { GET(req): { body: { matched: 'wildcard' } } },
}
