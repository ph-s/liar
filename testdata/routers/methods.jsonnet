// Fixture for the every-HTTP-method tests. Kept separate from envelope.jsonnet
// so it can grow around exactly this one concern.
{
  // Declares all ten methods RFC 9110/9112 name, through a comprehension so no
  // method name is typed twice. Every handler echoes the same shape.
  '/any': {
    [m]: function(req) { body: { method: req.method, body: req.body } }
    for m in ['CONNECT', 'DELETE', 'GET', 'HEAD', 'OPTIONS', 'PATCH', 'POST', 'PUT', 'QUERY', 'TRACE']
  },

  // Declares QUERY alone: HEAD is answered from GET only, so neither a HEAD nor
  // a GET reaches it.
  '/search': {
    QUERY(req): { body: { body: req.body, count: req.count } },
  },

  // A route that declares OPTIONS itself, for the preflight-dedupe test:
  // Access-Control-Allow-Methods must still name it once.
  '/explicit-options': {
    GET: { body: { ok: true } },
    OPTIONS(req): { body: { method: req.method } },
  },
}
