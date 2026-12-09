// MUST be rejected at load: the same param name appears twice.
{
  '/a/{id}/b/{id}': { GET(req): { body: {} } },
}
