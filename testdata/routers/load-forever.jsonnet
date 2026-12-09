// A router that cannot finish loading: a top-level field the route table forces
// is the same ~1e10-step fold as testdata/eval/forever.jsonnet. std.foldl is a
// Go builtin, so it never reaches the stack limit and only a timeout can end it.
{
  '/fast': { GET: { body: { ok: true } } },
  '/forever': if std.foldl(
    function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
    std.range(1, 100000),
    0,
  ) > 0 then { GET: { body: { ok: true } } } else {},
}
