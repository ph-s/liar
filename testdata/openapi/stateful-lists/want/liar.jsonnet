// List shapes (1), as a mock.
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

(import 'routes/articles.jsonnet')
+ (import 'routes/books.jsonnet')
+ (import 'routes/charges.jsonnet')
+ (import 'routes/orders.jsonnet')
+ (import 'routes/things.jsonnet')
+ (import 'routes/widgets.jsonnet')
+ {
  // What the records in data/ are checked against each time the mock loads, hidden so
  // it is not a route. liar routes and the MCP routes tool report what it finds.
  checks:: import 'lib/check.libsonnet',
  // What the stateful resources start as, and return to on a restart or when data/
  // changes: each collection is its data/ file's records by key. A write changes them
  // in memory; data/ is never written.
  store:: {
    // TODO(liar): add the records a test needs to data/ArticleResource.json.
    ArticleResource: api.index(import 'data/ArticleResource.json', 'id'),
    // TODO(liar): add the records a test needs to data/Book.json.
    Book: api.index(import 'data/Book.json', 'id'),
    // TODO(liar): add the records a test needs to data/Charge.json.
    Charge: api.index(import 'data/Charge.json', 'id'),
    // TODO(liar): add the records a test needs to data/Order.json.
    Order: api.index(import 'data/Order.json', 'id'),
    // TODO(liar): add the records a test needs to data/Thing.json.
    Thing: api.index(import 'data/Thing.json', 'id'),
    // TODO(liar): add the records a test needs to data/Widget.json.
    Widget: api.index(import 'data/Widget.json', 'id'),
  },
}
