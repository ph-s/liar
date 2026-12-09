// A route that never finishes: the same ~1e10-step fold as testdata/routers/load-forever.jsonnet,
// at request time, so only --timeout ends it, with the 504 liar serve answers.
{
  '/forever': {
    GET(req): {
      body: std.foldl(
        function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
        std.range(1, 100000),
        0,
      ),
    },
  },
}
