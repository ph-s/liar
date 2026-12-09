// A router whose hidden store:: field cannot finish evaluating, though its
// routes load at once. See load-forever.jsonnet.
{
  store:: {
    items: {
      a: {
        n: std.foldl(
          function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
          std.range(1, 100000),
          0,
        ),
      },
    },
  },
  '/fast': { GET: { body: { ok: true } } },
}
