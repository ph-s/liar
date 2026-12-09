// A mock written by hand, with no spec: liar test runs the tests/ beside it all the same.
{
  '/health': { GET: { body: { ok: true } } },
  '/notes': { POST(req): { status: 201, body: req.body } },
}
