local helpers = import 'lib/natives.libsonnet';
local name = 'rand.int';
{
  '/a': { GET: { body: std.native('rand.int')(1, 6) } },
  '/b': { GET(req): { body: std.native('uuid.v4x')(1) } },
  '/c': { GET(req): { body: helpers.when(req) } },
  '/d': { GET(req): { body: std.native(name)(1, 6) } },
  '/e': { GET(req): { body: std.sortBy([2, 1], function(x) x) } },
}
