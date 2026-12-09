// A mock of HTTP status codes, in the style of httpstat.us: GET /status/404
// really answers 404, GET /status/302 really redirects, GET /status/204 really
// sends zero bytes, GET /status/503?sleep=2000 really takes two seconds. The
// subject is the feature -- an envelope is a whole HTTP response, not a
// JSON-body shortcut, and every route here is nothing but an envelope.
//
// Two things the envelope still will not do, both on purpose:
//
//   - 1xx. liar rejects `status` outside 200-599: net/http treats an
//     informational status as an interim response, so `status: 100` would
//     silently finish as an empty 200. The dataset starts at 200.
//   - Frame the response. Content-Length, Transfer-Encoding, Connection and
//     Liar are rejected if an envelope declares them. That
//     rejection is what makes a missing Liar mean "this came from the router
//     file" -- and every response here has none, because every one is yours.

local statuses = import 'data/statuses.json';
local api = import 'liar/api.libsonnet';
local status = import 'lib/status.libsonnet';

{
  // The catalogue, as a plain array: 21 rows need no pages. `?class=4xx`
  // keeps one class.
  '/status': {
    GET(req): { body: api.filter(statuses, req, 'class') },
  },

  // The code as a real response. `{code}` arrives as a string and is compared
  // as one; an unknown code is a 404. The helper in lib/ builds the envelope.
  '/status/{code}': {
    GET(req): status.of(statuses, req.path.code, req.query),
  },

  // A dependency that fails now and then, for a client's retry logic: every
  // third call is a 503. req.count.route numbers the calls to this route from
  // 1 since the server started, so the failures land on the same calls on
  // every run.
  '/flaky': {
    GET(req):
      if req.count.route % 3 == 0
      then { status: 503, headers: { 'Retry-After': '1' }, body: { call: req.count.route, ok: false } }
      else { body: { call: req.count.route, ok: true } },
  },

  // A static route, so the file still shows both halves of the static/dynamic
  // rule: this value is not a function, so it is served as-is and the request
  // is ignored.
  '/health': {
    GET: { body: { ok: true } },
  },
}
