// A benchmark harness. NOT examples/-facing and NOT a pattern to copy: it
// exists to be measured. The reference example builds its own dataset
// route, independently of this one.
//
// users.json is generated into a temporary directory at benchmark setup
// rather than committed. It is derived data, and ~1.5 MB of it would be most
// of this repository; a fixed generator (no RNG, no clock) reproduces
// it byte-for-byte on every machine, which is what makes the latency of the
// edit loop that it measures comparable at all.
local users = import 'users.json';

{
  '/health': {
    GET: { body: { ok: true } },
  },

  // Filter by an optional query param, then paginate. This is the edit loop's
  // latency goal, "a route over a 10,000-record JSON file serves a filtered,
  // paginated page", made concrete and measurable.
  '/users': {
    GET(req):
      local matching =
        if 'department' in req.query
        then std.filter(function(u) u.department == req.query.department, users)
        else users;
      local limit = if 'limit' in req.query then std.parseInt(req.query.limit) else 20;
      local offset = if 'offset' in req.query then std.parseInt(req.query.offset) else 0;
      {
        body: {
          total: std.length(matching),
          limit: limit,
          offset: offset,
          items: matching[offset:offset + limit],
        },
      },
  },

  '/users/{id}': {
    GET(req):
      local id = std.parseInt(req.path.id);
      local matches = std.filter(function(u) u.id == id, users);
      if std.length(matches) > 0
      then { body: matches[0] }
      else { status: 404, body: { 'error': 'user not found', id: req.path.id } },
  },
}
