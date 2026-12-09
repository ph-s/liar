// Fixtures for the -v request/response/trace capture. Each route
// pins one thing the verbose block must show.
local http = import 'liar/http.libsonnet';

{
  '/ok': {
    GET: { body: { hello: 'world' } },
  },

  // Echoes the body back, so a test can check the request body appears in the
  // block and the response body alongside it.
  '/echo': {
    POST(req): { body: req.body },
  },

  // std.trace is in the evaluated path (it wraps the body value), so it
  // actually fires; an unreferenced `local _ = std.trace(...)` would not.
  '/trace': {
    GET(req): { body: std.trace('handled ' + req.method + ' /trace', { ok: true }) },
  },

  // A trace past the 64 KiB the tap keeps of one, which -v prints whole.
  '/trace-long': {
    GET(req): { body: std.trace(std.join('', std.makeArray(70000, function(i) 't')), { ok: true }) },
  },

  // A body well over the 4 KiB log cap, to prove truncation names the dropped
  // byte count.
  '/big': {
    GET: { body: { blob: std.join('', std.makeArray(5000, function(i) 'x')) } },
  },

  '/boom': {
    GET(req): error 'kaboom',
  },

  '/reject': {
    GET(req): http.reject('no thanks'),
  },
}
