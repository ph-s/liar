{
  ids(rows):: [r.id for r in std.sortBy(rows, function(r) r.id)],
}
