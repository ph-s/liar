// JSON Schema, checked inside the mock: what a request body or a record gets wrong, before a
// client or a test meets it. Validation is offline: a `$ref` to another document is an error,
// never a fetch.
//
//   local schema = import 'liar/schema.libsonnet';
//   local user = { type: 'object', required: ['name'], properties: { name: { type: 'string' } } };
//   { '/users': { POST(req):
//       local violations = schema.validate(user, req.body);
//       if violations == [] then { status: 201, body: req.body }
//       else { status: 422, body: { violations: violations } } } }
//
// This ships inside the binary as `import 'liar/schema.libsonnet'` and is optional, like the
// other libraries.
{
  // Every violation of instance against the JSON Schema schema, as a list of strings, each naming
  // where in instance it is; [] when instance holds.
  validate(schema, instance):: std.native('validate')(schema, instance),
}
