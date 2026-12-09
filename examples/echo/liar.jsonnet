// An echo server: every path, under every method listed below, answers with the
// request object the route was called with, so `curl` shows what a route sees
// for a request without a guess at how a header is keyed or a query string
// splits.
//
//   curl -s 'localhost:8080/users/7?tag=a&tag=b' -H 'Cookie: session=abc'
//
// The answer is { req, now }:
//
//   - `req` is the whole request object. `req.store`, the data clients have
//     written, is hidden so that `body: req` elsewhere does not dump it; here it
//     is made visible with `:::`. This file declares no `store::`, so it is
//     {}; in a router that declares one, it holds what clients have written.
//   - `now` is the mock's clock, the other value a route reads without being
//     handed it. It is frozen, so it is the same on every call unless `--clock`
//     says otherwise.
//
// A `--var name=value` is not in the answer. Jsonnet has no way to list the
// external variables it was given, and `std.extVar` on a name nobody bound is an
// error rather than a null, so a router reads only the names it already knows.

local time = import 'liar/time.libsonnet';

// HEAD is not listed: liar answers it from GET, without the body. A method's
// name is not checked against a list, so an extension method such as PROPFIND
// echoes too once it is added here.
local methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS', 'QUERY'];

local echo = {
  [m](req): { body: { req: req { store::: super.store }, now: time.now() } }
  for m in methods
};

{
  // A wildcard needs at least one segment, so the root is its own route.
  '/': echo,
  '/{rest...}': echo,
}
