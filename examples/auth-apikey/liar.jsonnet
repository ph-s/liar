// The smallest credential check: a shared secret in a request header. Two
// things this example is really about, both of which trip people up in any
// liar auth mock:
//
//   - Header keys are canonical. The client sends `X-API-Key`; the
//     handler sees `req.headers['X-Api-Key']`. lib/auth.libsonnet reads the
//     canonical spelling -- the wire spelling would never match.
//   - A guard is a wrapper, not a step. lib/auth.libsonnet constructs the
//     protected body only after the key checks out, so a route physically
//     cannot serve data past a failed check.
//
// Every response here is the liar file's own, a 401 included, so none carries
// a Liar marker. liar has no 401 of its own; its 404 for a path no route
// matches, and its 405 for a method a route does not declare, carry one.

local keys = import 'data/keys.json';
local orders = import 'data/orders.json';
local auth = import 'lib/auth.libsonnet';

{
  // Static route: the value is not a function, so it is served as-is and the
  // request is never read. A health check sits outside auth.
  '/health': {
    GET: { body: { ok: true } },
  },

  // The accepted keys, so they are copy-pasteable into curl. A real API would
  // never expose this; a mock has nothing to hide.
  '/keys': {
    GET: { body: keys },
  },

  // Guarded. `function(key)` runs only for a known key; `key` is its row from
  // data/keys.json.
  '/orders': {
    GET(req): auth.guard(keys, req, function(key) {
      body: { principal: key.principal, plan: key.plan, orders: orders },
    }),
  },
}
