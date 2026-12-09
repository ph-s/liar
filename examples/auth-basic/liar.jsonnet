// HTTP Basic (RFC 7617). Two things worth seeing:
//
//   - Decoding a credential. std.base64Decode turns `Basic YWxpY2U6czNjcmV0`
//     into `alice:s3cret`. It raises on a malformed string, so lib/auth.libsonnet
//     checks the shape first -- `Authorization: Basic !!!!` is a clean 401, not
//     a Jsonnet stack trace.
//   - The challenge. Every 401 carries `WWW-Authenticate: Basic ...`, the
//     header that makes a browser pop its login box and tells a client which
//     scheme to use. One line, and most mocks skip it.
//
// data/users.json holds cleartext passwords on purpose. A mock that hashed
// them would be pretending to do work it does not do (there is no real crypto
// in a route); the honest move is to make the fixture obviously a fixture.
// bob's password contains a colon, which is why the decode splits on the
// first one only.
//
// Every response is the router's own, 401 included, so none carries a Liar
// marker.

local orders = import 'data/orders.json';
local users = import 'data/users.json';
local auth = import 'lib/auth.libsonnet';

{
  '/health': {
    GET: { body: { ok: true } },
  },

  // Guarded. Echoes who you authenticated as -- the smallest proof the
  // credential was actually read.
  '/whoami': {
    GET(req): auth.guard(users, req, function(user) {
      body: { user: user.user, name: user.name },
    }),
  },

  '/orders': {
    GET(req): auth.guard(users, req, function(user) {
      body: { user: user.user, orders: orders },
    }),
  },
}
