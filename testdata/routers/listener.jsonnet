// The listener systest/run.sh starts for a suite whose Hurl file names
// {{listener}}: a mock that keeps every request sent to it, so the suite reads
// what another mock's `send` delivered from this one's /_liar/store.
{
  store:: { received: {} },
  '/{rest...}': {
    [m]: function(req) {
      status: 204,
      body: null,
      store: { received: {
        ['%04d' % req.count.server]: {
          method: req.method,
          path: '/' + req.path.rest,
          target: req.target,
          headers: req.headers,
          body: req.body,
        },
      } },
    }
    // QUERY and NOTIFY too: an imported spec's callbacks are sent under the method each
    // operation names, and systest/import-callbacks.hurl reads those.
    for m in ['POST', 'PUT', 'PATCH', 'DELETE', 'GET', 'QUERY', 'NOTIFY']
  },
}
