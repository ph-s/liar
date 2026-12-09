// Every HTTP status code as its own route, and every route a literal envelope:
// nothing here is a function, so this whole table is static and no
// request is ever read. The object comprehension builds one route per row of
// data/statuses.json -- `for` sits in the key position, so a route *value* is
// still never a function and the file stays static while being driven by data.
//
// GET /status/404 really answers 404; GET /status/302 really redirects; the
// status is a plain field on the envelope, nothing more. The body carries the
// same fact in the three representations a client normally negotiates for --
// application/json, text/plain, text/html. liar serves the JSON one (it is the
// default Content-Type); the other two ride along as data so the reader sees
// what a negotiating server would return for each Accept. Picking one by the
// request's Accept header would make the route a function, and the file no
// longer static.
//
// 204 and 304 send no body at all -- the content that fits "No Content" is
// none. 1xx has no route: liar rejects `status` below 200, since
// net/http would turn it into an interim response and an implicit empty 200.

local statuses = import 'data/statuses.json';

local phrase(s) = std.toString(s.code) + ' ' + s.text;

// The body every non-bodiless code carries: one entry per media type a caller
// would ask for. The reason phrases are plain ASCII words, so the html form
// needs no escaping.
local body(s) = {
  'application/json': { code: s.code, text: s.text, class: s.class, description: s.description },
  'text/plain': phrase(s),
  'text/html': '<!doctype html><title>' + phrase(s) + '</title><h1>' + phrase(s) + '</h1>',
};

local bodiless(s) = s.code == 204 || s.code == 304;

{
  // The index, itself a static route: the whole list, served as-is.
  '/status': { GET: { body: statuses } },
}
+ {
  ['/status/' + std.toString(s.code)]: {
    GET: {
      status: s.code,
      [if 'headers' in s then 'headers']: s.headers,
      body: if bodiless(s) then null else body(s),
    },
  }
  for s in statuses
}
