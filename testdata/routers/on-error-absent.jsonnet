// on-error.jsonnet's routes without its onError::: what liar answers on its
// own, which a failing onError:: must answer byte for byte.
local forever = std.foldl(
  function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
  std.range(1, 100000),
  0,
);

{
  '/{mode}/multi': {
    GET: { body: { read: true } },
    POST(req): { status: 201, body: req.body },
  },
  '/boom': { GET(req): error 'the route failed' },
  '/forever': { GET(req): { body: forever } },
}
