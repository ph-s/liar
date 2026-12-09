// MUST be rejected at load: the pattern does not start with "/".
{
  'users/{id}': { GET(req): { body: { id: req.path.id } } },
}
