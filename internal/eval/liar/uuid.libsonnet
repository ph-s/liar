// UUIDs that are the same on every run, for the ids a spec's examples do not cover for every
// record.
//
//   local uuid = import 'liar/uuid.libsonnet';
//   [{ id: uuid.v4(i), name: 'user %d' % i } for i in std.range(1, 3)]
//
// This ships inside the binary as `import 'liar/uuid.libsonnet'` and is optional, like the other
// libraries.
{
  // A version-4-shaped UUID derived from seed, a number or a string: the same seed always gives
  // the same UUID. It is std.md5(std.toString(seed)) with the version and variant bits set, so it
  // is not random, and a number and its string (1 and '1') give the same one.
  v4(seed):: std.native('uuid.v4')(seed),

  // The RFC 9562 version-5 UUID of name in namespace, a UUID such as one of `namespace`'s.
  v5(namespace, name):: std.native('uuid.v5')(namespace, name),

  // RFC 9562's namespaces for v5.
  namespace:: {
    dns: '6ba7b810-9dad-11d1-80b4-00c04fd430c8',
    url: '6ba7b811-9dad-11d1-80b4-00c04fd430c8',
    oid: '6ba7b812-9dad-11d1-80b4-00c04fd430c8',
    x500: '6ba7b814-9dad-11d1-80b4-00c04fd430c8',
  },
}
