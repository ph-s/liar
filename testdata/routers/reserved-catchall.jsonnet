// A wildcard that would match every path, /_liar/ included, and a route that
// answers what req.count says.
{
  store:: { notes: { '1': { id: 1, text: 'first' } } },
  '/count': { GET(req): { body: req.count } },
  '/{path...}': { GET(req): { body: { routed: req.path.path } } },
}
