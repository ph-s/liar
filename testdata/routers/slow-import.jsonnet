// Same shape as rails.jsonnet's '/slow': finite (~0.35s), not recursive, so
// it is slow only because std.foldl (a Go builtin) does real work, never
// because it is deep. Forcing this import is what imports-slow.jsonnet's
// '/import-slow' route does.
std.foldl(
  function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 1000), 0),
  std.range(1, 400),
  0,
)
