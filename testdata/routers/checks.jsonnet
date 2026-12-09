// A router that checks what it serves from: the checks are a hidden field, a
// list of problems, each printed as a load warning.
local users = [{ id: 1 }, { id: 1 }];
{
  checks:: [
    "users[%d].id: %d is also users[0]'s id" % [i, users[i].id]
    for i in std.range(1, std.length(users) - 1)
    if users[i].id == users[0].id
  ],
  '/users': { GET: { body: users } },
}
