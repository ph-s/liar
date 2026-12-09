{
  '/health': { GET: { body: { ok: true } } },
  '/echo': { POST(req): { status: 201, body: req.body } },
  '/users/{id}': { GET(req): { body: { id: req.path.id } } },
}
