// Deliberately expensive: ~1e10 primitively-stepped additions via std.foldl
// (a Go builtin, so it consumes no Jsonnet stack and never hits the stack limit).
// Long enough that if --timeout's interrupt failed to fire, evaluating
// this file would run for minutes rather than finish quickly; see
// testdata/routers/rails.jsonnet's '/forever' for the same fixture shape.
{
  sum: std.foldl(
    function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
    std.range(1, 100000),
    0,
  ),
}
