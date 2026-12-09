// http.reject in a route, beside the failures that share its text and are not
// a rejection.
local http = import 'liar/http.libsonnet';

{
  '/reject': { GET(req): http.reject('qty: must be positive') },
  '/assert-reject': { GET(req): assert false : http.reject('qty: must be positive'); {} },
  '/assert': { GET(req): assert false : 'qty: must be positive'; {} },
  '/error': { GET(req): error 'qty: must be positive' },
  '/not-a-string': { GET(req): http.reject(1) },
  '/two-arguments': { GET(req): std.native('http.reject')('a', 'b') },
}
