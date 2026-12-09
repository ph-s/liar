// A write that traces what it read, so a test can tell which of its attempts a
// captured trace came from.
{
  store:: { tickets: {} },
  '/tickets': {
    POST(req):
      local n = std.length(std.objectFields(req.store.tickets));
      std.trace(
        'this attempt read %d tickets' % n,
        { status: 201, body: { read: n }, store: { tickets: { ['mine' + n]: { read: n } } } }
      ),
  },
}
