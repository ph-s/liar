// Statuses (1), as a mock.
//
// liar import wrote these files from openapi.yaml, once: they are yours to edit, and
// importing again will not overwrite them.
//
//   routes/  what each operation answers, a file per tag
//   model/   what a record looks like, and new(fields) to make one
//   schema/  the same schemas as JSON Schema, which a request body is checked against
//   data/    the records a list or a lookup answers, a JSON file per model
//   lib/     respond.libsonnet: how an operation answers, and Prefer: code=…
//            check.libsonnet: what data/ is checked against; liar routes reports it
//
// A stateful resource keeps what clients write, in memory, starting from data/. A
// stateless operation answers as the spec describes and keeps nothing: where a test
// needs more of one, its route is where to write it.
//
//   stateful Account at /accounts and /accounts/{id}, keyed by id (a create without one takes the next integer, as a string), from data/Account.json: GET /accounts lists; POST /accounts creates; GET /accounts/{id} reads; PATCH /accounts/{id} merges; DELETE /accounts/{id} removes
//   to do on POST /accounts: return '422' when the owner is under 18, or the currency is not one the bank holds.
//   to do on PATCH /accounts/{id}: when the request should get '412' (Precondition Failed), return it.
//   to do on DELETE /accounts/{id}: when the request should get '409', return it.

local api = import 'liar/api.libsonnet';

(import 'routes/accounts.jsonnet')
+ {
  // What the records in data/ are checked against each time the mock loads, hidden so
  // it is not a route. liar routes and the MCP routes tool report what it finds.
  checks:: import 'lib/check.libsonnet',
  // What the stateful resources start as, and return to on a restart or when data/
  // changes: each collection is its data/ file's records by key. A write changes them
  // in memory; data/ is never written.
  store:: {
    Account: api.index(import 'data/Account.json', 'id'),
  },
}
