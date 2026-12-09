// The public-API natives as a route reads them: the clock, a seeded id and a
// signed token, and a token checked by the clock.
local jwt = import 'liar/jwt.libsonnet';
local time = import 'liar/time.libsonnet';
local uuid = import 'liar/uuid.libsonnet';

local secret = 'test-secret';

{
  '/session': {
    POST(req):
      local now = time.now();
      {
        status: 201,
        headers: { 'Last-Modified': time.format(now, 'http') },
        body: {
          id: uuid.v4('session-%d' % req.count.route),
          createdAt: now,
          token: jwt.sign({ sub: 'u1', iat: time.unix(now), exp: time.unix(time.add(now, '1h')) }, secret, 'HS256'),
        },
      },
  },
  '/me': {
    GET(req):
      local auth = std.get(req.headers, 'Authorization', '');
      local v = jwt.verify(std.strReplace(auth, 'Bearer ', ''), secret, ['HS256']);
      if v.ok then { body: { sub: v.claims.sub } } else { status: 401, body: { 'error': v.reason } },
  },
}
