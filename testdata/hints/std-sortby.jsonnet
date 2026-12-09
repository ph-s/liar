local orders = [{ id: 2 }, { id: 1 }];
{ ids: [o.id for o in std.sortBy(orders, function(o) o.id)] }
