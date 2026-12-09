// Keywords (1), as a mock.
//
// liar import wrote these files from openapi.yaml, once: they are yours to edit, and
// importing again replaces them only with --overwrite.
//
//   routes/  what each operation answers, a file per tag
//   model/   what a record looks like, and new(fields) to make one
//   schema/  the same schemas as JSON Schema, which a request body is checked against
//   data/    the records a list or a lookup answers, a JSON file per model
//   lib/     check.libsonnet: what data/ is checked against; liar check reports it
//            errors.jsonnet: the error body the operations share, and onError::
//            schemas.libsonnet: the schemas a request body is checked against
//
// What became stateful and what did not is what liar import printed. Each place left to
// write is marked in the file it is about, and liar import's last line says how to list them.
//
// The spec's server is https://api.example.com/v1,
// so every path is served under /v1, where a client configured with the spec's own
// base URL looks for it. Change base to serve them elsewhere.
local api = import 'liar/api.libsonnet';
local base = '/v1';
local routes =
  (import 'routes/accounts.jsonnet')
  + (import 'routes/labels.jsonnet')
  + (import 'routes/pets.jsonnet');

{ [base + p]: routes[p] for p in std.objectFields(routes) }
+ {
  // What liar answers in place of its own Problem Details when a request is not one the spec
  // declares, hidden so it is not a route.
  onError:: (import 'lib/errors.jsonnet').own,
  // What the records in data/ are checked against each time the mock loads, hidden so
  // it is not a route. liar routes and the MCP routes tool report what it finds.
  checks:: import 'lib/check.libsonnet',
  // What the stateful resources start as, and return to on a restart or when data/
  // changes: each collection is its data/ file's records by key. A write changes them
  // in memory; data/ is never written.
  store:: {
    // TODO(liar): add the records a test needs to data/Account.json.
    Account: api.index(import 'data/Account.json', 'id'),
  },
}
