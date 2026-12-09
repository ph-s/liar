// Read top to bottom: this file is the whole convention. A router is one
// object of paths; each path maps HTTP methods to an answer, and the
// list-and-lookup work comes from `liar/api.libsonnet`, which ships in the
// binary.

local users = import 'data/users.json';
local api = import 'liar/api.libsonnet';

// What `api.list` and `api.one` read: the rows, and the property that finds one. Any
// JSON array will do.
local usersDoc = { rows: users, key: 'id' };

{
  // Static route: the value is not a function, so it is served as-is.
  '/health': {
    GET: { body: { ok: true } },
  },

  // Dynamic route: the value IS a function, so it is called with the request.
  // api.list returns that function, { GET(req): ... }: the rows, paged by
  // ?limit= and ?offset=, and a 400 naming either one when it is not an
  // integer.
  '/users': api.list(usersDoc),

  // A path param is always a string, and api.one compares it as one, so
  // GET /users/abc is a 404 like any other missing user, not a stack trace.
  '/users/{id}': api.one(usersDoc),

  // Literal beats param: this wins over /users/{id} for GET /users/me.
  '/users/me': {
    GET: { body: users[0] },
  },
}
