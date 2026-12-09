// JWT bearer tokens checked the way the API being mocked checks them: the
// signature against a shared secret (HS256), `exp` and `nbf` against the mock's
// clock, then the issuer and audience this API trusts, then the scope a route
// needs. Every failure up to the scope is a 401; a token that passes all of it
// but lacks the scope is a 403.
//
// The mock's clock is frozen at 2025-04-01T12:34:56Z unless `--clock` says
// otherwise, so the sample tokens in data/tokens.json are valid, expired or
// not yet valid on every run. Serve with `--clock real` and every one of them
// has expired.
//
// Every response is the router's own, 401 and 403 included -- no Liar marker.

local orders = import 'data/orders.json';
local tokens = import 'data/tokens.json';
local jwt = import 'liar/jwt.libsonnet';

// Every sample token is signed with this, so it also verifies in any JWT
// library. An API that signs with RS256 or ES256 puts its PEM public key here
// and names that algorithm below instead.
local secret = 'liar-example-secret';

// What a verified token must also say before this API trusts it. jwt.verify
// checks the signature and the clock, not who the token was issued by or for.
local issuer = 'https://auth.example.com';
local audience = 'orders-api';

// The token from `Authorization: Bearer <token>`, or '' when there is none.
// RFC 7235: the scheme word is case-insensitive.
local bearer(req) =
  local parts = std.splitLimit(std.get(req.headers, 'Authorization', ''), ' ', 1);
  if std.length(parts) == 2 && std.asciiLower(parts[0]) == 'bearer' then parts[1] else '';

// RFC 7519: `aud` is one audience or an array of them.
local isFor(claims, audience) =
  local aud = std.get(claims, 'aud');
  if std.isArray(aud) then std.member(aud, audience) else aud == audience;

local deny(status, err, description) = {
  status: status,
  headers: { 'WWW-Authenticate': 'Bearer realm="orders", error="%s"' % err },
  body: { 'error': err, error_description: description },
};

// `grant(claims)` builds the answer only for a token that holds, so a route
// cannot serve data past a failed check. `scope` is null for a route that
// needs only to know who is asking.
local guard(req, scope, grant) =
  local token = bearer(req);
  local v = jwt.verify(token, secret, ['HS256']);
  if token == '' then {
    status: 401,
    headers: { 'WWW-Authenticate': 'Bearer realm="orders"' },
    body: { 'error': 'invalid_request', error_description: 'no bearer token' },
  }
  // A bad signature, an expired token and a malformed one are all
  // invalid_token; the reason jwt.verify gives says which.
  else if !v.ok then deny(401, 'invalid_token', v.reason)
  else if std.get(v.claims, 'iss') != issuer then deny(401, 'invalid_token', 'untrusted issuer')
  else if !isFor(v.claims, audience) then deny(401, 'invalid_token', 'wrong audience')
  // scope is a space-delimited string, the RFC 6749 convention.
  else if scope != null && !std.member(std.split(std.get(v.claims, 'scope', ''), ' '), scope) then
    deny(403, 'insufficient_scope', 'the token lacks the %s scope' % scope)
  else grant(v.claims);

{
  '/health': {
    GET: { body: { ok: true } },
  },

  // The sample tokens, each tagged with what it shows, to paste into curl.
  '/tokens': {
    GET: { body: tokens },
  },

  // Authenticated, with no scope required: any token that verifies is
  // answered, so a token without orders:read gets a 200 here and a 403 below.
  '/whoami': {
    GET(req): guard(req, null, function(claims) { body: claims }),
  },

  '/orders': {
    GET(req): guard(req, 'orders:read', function(claims) {
      body: { principal: std.get(claims, 'sub'), name: std.get(claims, 'name'), orders: orders },
    }),
  },
}
