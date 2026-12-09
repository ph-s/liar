// A router that declares a pattern under the reserved prefix.
{
  '/ok': { GET: { body: 1 } },
  '/_liar/reset': { POST: { status: 204, body: null } },
}
