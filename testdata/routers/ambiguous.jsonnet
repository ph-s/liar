// MUST be rejected at load: both patterns are a single literal segment
// followed by one param, so they have identical specificity and can never
// be disambiguated for a request like GET /users/42.
{
  '/users/{id}': { GET(req): { body: { by: 'id', value: req.path.id } } },
  '/users/{name}': { GET(req): { body: { by: 'name', value: req.path.name } } },
}
