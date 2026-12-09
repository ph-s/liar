// Envelope and HTTP-level fixtures for internal/server. Every route here
// exists to pin one response-rendering rule; the happy path lives in
// examples/minimal/.
{
  // Defaults: status 200, Content-Type application/json.
  '/static': {
    GET: { body: { ok: true } },
  },

  // A pattern declaring two methods, for 405 and its Allow header.
  '/multi': {
    GET: { body: { read: true } },
    POST(req): { status: 201, body: req.body },
  },

  '/status': {
    GET: { status: 418, body: { teapot: true } },
  },

  '/headers': {
    GET: {
      headers: { 'X-Mock': 'yes', 'Cache-Control': 'no-store' },
      body: { ok: true },
    },
  },

  // What a paginated list answers with: headers a browser hides from a page
  // unless CORS exposes them, beside ones it never hides or never shows.
  '/paged': {
    GET: {
      headers: {
        'X-Total-Count': '42',
        Link: '</paged?page=2>; rel="next"',
        'Cache-Control': 'no-store',
        Vary: 'Accept',
        'Set-Cookie': 'session=1',
      },
      body: [],
    },
  },

  // A non-JSON Content-Type: the body is a string and is written verbatim.
  '/html': {
    GET: {
      headers: { 'Content-Type': 'text/html; charset=utf-8' },
      body: '<h1>hi</h1>',
    },
  },

  // A JSON string body still manifests as a JSON document under a JSON type.
  '/json-string': {
    GET: { body: 'hi' },
  },

  '/no-content': {
    GET: { status: 204, body: null },
  },

  // 205, like 204 and 304, is bodiless (RFC 9110 15.3.6): the null body is
  // discarded and no Content-Type is defaulted in.
  '/reset-content': {
    GET: { status: 205, body: null },
  },

  // delay: how long serve waits after evaluation, in milliseconds,
  // read from the query so one route serves every timing test.
  '/delayed': {
    GET(req): { body: { ok: true }, delay: if 'ms' in req.query then std.parseInt(req.query.ms) else 0 },
  },

  '/null-body': {
    GET: { body: null },
  },

  // Echoes back one path param, to pin percent-decoding: the value of {id}
  // for /escaped/a%2Fb must be the single segment "a/b".
  '/escaped/{id}': {
    GET(req): { body: { id: req.path.id } },
  },

  // Echoes the request object back, to pin its shape end to end.
  '/echo/{id}': {
    POST(req): {
      body: {
        method: req.method,
        id: req.path.id,
        query: req.query,
        queryAll: req.queryAll,
        contentType: if 'Content-Type' in req.headers then req.headers['Content-Type'] else null,
        accept: if 'Accept' in req.headersAll then req.headersAll.Accept else [],
        payload: req.body,
      },
    },
  },

  '/request-host': { GET(req): { body: req.host } },
  '/request-authority': { GET(req): { body: req.authority } },
  '/request-link/{id}': {
    GET(req): { body: { scheme: req.scheme, target: req.target, route: req.route, cookies: req.cookies } },
  },
  '/count/{id}': {
    local count(req) = { body: req.count },
    GET: count,
    POST: count,
  },
  '/count-other': { GET(req): { body: req.count } },

  // Rejected at render time, each for a different reason.
  '/bad-html': {
    GET: { headers: { 'Content-Type': 'text/html' }, body: { not: 'a string' } },
  },
  '/bad-status': {
    GET: { status: 99, body: {} },
  },
  '/bad-status-type': {
    GET: { status: 'created', body: {} },
  },
  '/bad-headers': {
    GET: { headers: { 'X-Multi': ['a', 'b'] }, body: {} },
  },
  '/no-body': {
    GET: { status: 200 },
  },
  '/unknown-field': {
    GET: { body: {}, bodyy: { typo: true } },
  },
  '/not-an-envelope': {
    GET(req): [1, 2, 3],
  },
  // Resolving to null is its own case: json.Unmarshal accepts null into a
  // map, so without a check of its own it would reach the missing-body
  // error, whose advice ("use null for an empty one") describes exactly what
  // this route does.
  '/null-envelope': {
    GET(req): null,
  },
  // 1xx cannot be served: net/http treats it as an interim response and the
  // request then completes with an implicit empty 200.
  '/informational': {
    GET: { status: 100, body: null },
  },
  // Content-Length frames the response rather than describing it; declaring
  // it here would override the real body length.
  '/bad-content-length': {
    GET: { headers: { 'Content-Length': '999' }, body: { a: 1 } },
  },
  '/bad-delay': {
    GET: { body: {}, delay: -1 },
  },
  '/bad-delay-type': {
    GET: { body: {}, delay: '2000' },
  },
  '/delay-too-long': {
    GET: { body: {}, delay: 300001 },
  },
  // Liar marks a response as liar's own; a route declaring it could let
  // a faked response impersonate one.
  '/declares-marker': {
    GET: { headers: { Liar: 'not-found' }, body: { a: 1 } },
  },

  // A genuine runtime error in a handler body: lazy, so it never prevents
  // the route table from loading, and surfaces as a verbatim 500.
  '/boom': {
    GET(req): error 'kaboom',
  },
}
