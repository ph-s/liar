// A router whose hidden onError:: shapes liar's own client-error answers. The
// path's first segment says what the function does, so one router drives every
// marker through every way the function can answer or fail: '/{mode}/multi'
// answers GET and POST, so a DELETE there is a 405, a malformed POST a 400 and
// a large one a 413, and '/{mode}/ghost' is a 404.
//
// The load calls it with liar's sample errors, whose path is /sample, which
// takes the shaping branch: the router loads with no warning.
local forever = std.foldl(
  function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
  std.range(1, 100000),
  0,
);

{
  onError:: function(e)
    local mode = std.split(e.path, '/')[1];
    if mode == 'raise' then error 'onError gave up'
    else if mode == 'string' then 'not an answer'
    else if mode == 'forever' then { body: forever }
    else if mode == 'no-body' then { headers: { 'X-Shape': 'api' } }
    else if mode == 'delay' then { body: {}, delay: 10 }
    else if mode == 'marker' then { headers: { Liar: 'fake' }, body: {} }
    else if mode == 'text' then { headers: { 'Content-Type': 'text/plain' }, body: e.message }
    else if mode == 'traced' then std.trace('shaping ' + e.marker, { body: { code: e.marker } })
    else {
      // A status is ignored: the status is liar's.
      status: 200,
      headers: { 'X-Shape': 'api', Allow: 'NOTHING' },
      body: { code: e.marker, message: e.message, input: e },
    },

  '/{mode}/multi': {
    GET: { body: { read: true } },
    POST(req): { status: 201, body: req.body },
  },
  '/boom': { GET(req): error 'the route failed' },
  '/forever': { GET(req): { body: forever } },
}
