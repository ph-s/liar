// MUST be rejected at load: the wildcard segment is not the final segment.
{
  '/a/{rest...}/b': { GET(req): { body: {} } },
}
