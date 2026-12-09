// Proxy routes for internal/server/proxy_test.go. upstream is the test's own
// server and down a port nothing listens on, both bound as external variables.
local upstream = std.extVar('upstream');
{
  '/mocked': { GET: { body: { from: 'mock' } } },
  '/app/{rest...}': { GET: { proxy: upstream }, POST: { proxy: upstream } },
  '/based/{rest...}': { GET: { proxy: upstream + '/prefix?fixed=1' } },
  '/dynamic': {
    GET: function(req)
      if std.objectHas(req.query, 'mock') then { body: { from: 'mock' } } else { proxy: upstream },
    POST: function(req) { proxy: upstream },
  },
  '/down': { GET: { proxy: std.extVar('down') } },
  '/ws': { GET: { proxy: upstream } },

  '/bad/with-body': { GET: { proxy: upstream, body: null } },
  '/bad/relative': { GET: { proxy: '/elsewhere' } },
  '/bad/ftp': { GET: { proxy: 'ftp://example.com' } },
  '/bad/number': { GET: { proxy: 1 } },
}
