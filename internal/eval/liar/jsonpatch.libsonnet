// JSON Patch, RFC 6902: a list of add, remove, replace, move, copy and test operations, each
// at a JSON Pointer, that a client sends as application/json-patch+json to change part of a
// record.
//
//   local jsonpatch = import 'liar/jsonpatch.libsonnet';
//   jsonpatch.apply({ name: 'rex', tags: [] }, [{ op: 'add', path: '/tags/-', value: 'good' }])
//
// The operations apply in order, and a patch that fails at one applies none of them.
//
// This ships inside the binary as `import 'liar/jsonpatch.libsonnet'` and is optional, like the
// other libraries.
{
  // doc with patch applied, or an error naming the operation that failed and why.
  apply(doc, patch)::
    local r = std.native('jsonpatch.attempt')(doc, patch);
    if r['error'] == null then r.doc else error r['error'],

  // { doc, error }: the patched doc and a null error, or a null doc and why the patch failed,
  // for a route that answers a patch that does not apply with a 4xx rather than a 500.
  attempt(doc, patch):: std.native('jsonpatch.attempt')(doc, patch),
}
