// Callback with both schemas (1.0.0), as a mock.
//
// liar import wrote these files from openapi.yaml, once: they are yours to edit, and
// importing again replaces them only with --overwrite.
//
//   routes/  what each operation answers, a file per tag
//   model/   what a record looks like, and new(fields) to make one
//   schema/  the same schemas as JSON Schema, which a request body is checked against
//
// What became stateful and what did not is what liar import printed. Each place left to
// write is marked in the file it is about, and liar import's last line says how to list them.
(import 'routes/orders.jsonnet')
