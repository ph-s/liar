// An onError:: that never finishes, whatever the error: a load stops it at
// --timeout once and does not wait as long again for each marker.
{
  onError:: function(e) {
    body: std.foldl(
      function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
      std.range(1, 100000),
      0,
    ),
  },
  '/users': { GET: { body: [] } },
}
