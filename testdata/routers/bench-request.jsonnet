// The route BenchmarkEvaluateRoute calls: it reads a little of every part of
// the request, as a route that answers from it does, and none of the store.
{
  '/items/{id}': {
    POST(req): {
      body: {
        id: req.path.id,
        page: std.get(req.query, 'page', '1'),
        agent: std.get(req.headers, 'User-Agent', ''),
        items: if std.isArray(req.body) then std.length(req.body) else 1,
        count: req.count.route,
      },
    },
  },
}
