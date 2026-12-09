// Fixtures for the rejected marker: a route that rejects a request on purpose
// with http.reject, beside every other way a route can fail with the same
// text, each of which stays a config error.
local http = import 'liar/http.libsonnet';

// A check shared by routes, as a component test's double holds one contract
// in one place.
// A request that passes the check says ?ok=yes.
local ok(req) = std.get(req.query, 'ok') == 'yes';

local needsKey(req) =
  assert 'Idempotency-Key' in req.headers : http.reject('header Idempotency-Key: missing');
  true;

{
  // onError:: shapes liar's four client errors. A rejection is none of them,
  // so this body must never answer one.
  onError::
    function(e) { body: { shaped: true } },

  '/assert-reject': {
    GET(req): assert ok(req) : http.reject('qty: must be positive'); { status: 201, body: {} },
  },
  '/if-reject': {
    GET(req): if ok(req) then { status: 201, body: {} } else http.reject('qty: must be positive'),
  },
  '/helper-reject': {
    GET(req): assert needsKey(req); { status: 201, body: {} },
  },
  '/value-reject': {
    GET: http.reject('nothing may be read here'),
  },
  '/assert': {
    GET(req): assert ok(req) : 'qty: must be positive'; { status: 201, body: {} },
  },
  '/assert-bare': {
    GET(req): assert ok(req); { status: 201, body: {} },
  },
  '/error': {
    GET(req): if ok(req) then { status: 201, body: {} } else error 'qty: must be positive',
  },
  '/field-of-null': {
    GET(req): { body: req.body.qty },
  },
  '/reject-not-a-string': {
    GET(req): http.reject({ qty: 'must be positive' }),
  },
  // A rejection whose message itself fails: the error is the message's, so
  // the file is at fault.
  '/reject-message-fails': {
    GET(req): http.reject('qty: ' + req.query.qty),
  },
  '/own-500': {
    GET: { status: 500, headers: { 'Content-Type': 'text/plain; charset=utf-8' }, body: 'RUNTIME ERROR: qty: must be positive\n' },
  },
}
