// Updates (1), as a mock.
//
// liar import wrote these files from openapi.yaml, once: they are yours to edit, and
// importing again replaces them only with --overwrite.
//
//   routes/  what each operation answers, a file per tag
//   model/   what a record looks like, and new(fields) to make one
//   schema/  the same schemas as JSON Schema, which a request body is checked against
//   data/    the records a list or a lookup answers, a JSON file per model
//   lib/     check.libsonnet: what data/ is checked against; liar check reports it
//            schemas.libsonnet: the schemas a request body is checked against
//
// What became stateful and what did not is what liar import printed. Each place left to
// write is marked in the file it is about, and liar import's last line says how to list them.

local api = import 'liar/api.libsonnet';

(import 'routes/birds.jsonnet')
+ (import 'routes/cards.jsonnet')
+ (import 'routes/customers.jsonnet')
+ (import 'routes/docs.jsonnet')
+ (import 'routes/keys.jsonnet')
+ (import 'routes/notes.jsonnet')
+ (import 'routes/tags.jsonnet')
+ {
  // What the records in data/ are checked against each time the mock loads, hidden so
  // it is not a route. liar routes and the MCP routes tool report what it finds.
  checks:: import 'lib/check.libsonnet',
  // What the stateful resources start as, and return to on a restart or when data/
  // changes: each collection is its data/ file's records by key. A write changes them
  // in memory; data/ is never written.
  store:: {
    // TODO(liar): add the records a test needs to data/Bird.json.
    Bird: api.index(import 'data/Bird.json', 'id'),
    // TODO(liar): add the records a test needs to data/Card.json.
    Card: api.index(import 'data/Card.json', 'id'),
    // TODO(liar): add the records a test needs to data/Customer.json.
    Customer: api.index(import 'data/Customer.json', 'id'),
    // TODO(liar): add the records a test needs to data/Doc.json.
    Doc: api.index(import 'data/Doc.json', 'id'),
    // TODO(liar): add the records a test needs to data/Key.json.
    Key: api.index(import 'data/Key.json', 'name'),
    // TODO(liar): add the records a test needs to data/Note.json.
    Note: api.index(import 'data/Note.json', 'id'),
    // TODO(liar): add the records a test needs to data/Tag.json.
    Tag: api.index(import 'data/Tag.json', 'id'),
  },
}
