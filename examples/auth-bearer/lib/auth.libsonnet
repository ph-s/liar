// Bearer tokens (RFC 6750) with scope checks. The token is an opaque string
// looked up in a table: no structure, nothing to decode or verify, unlike a
// JWT. What this is about is the two ways a request gets turned away:
//
//   401 -- "I do not know who you are." No token, or an unknown one.
//   403 -- "I know exactly who you are, and the answer is no." A valid token
//          without the scope this route needs.
//
// Confusing the two is the most common authorization bug in a real API.
{
  // Pulls the token out of `Authorization: Bearer <token>`, '' if absent or
  // another scheme. RFC 7235: the scheme word is case-insensitive.
  bearer(req)::
    local parts = std.splitLimit(std.get(req.headers, 'Authorization', ''), ' ', 1);
    if std.length(parts) == 2 && std.asciiLower(parts[0]) == 'bearer' then parts[1] else '',

  // scope is a space-delimited string, the RFC 6749 convention.
  hasScope(row, want):: std.member(std.split(row.scope, ' '), want),

  // guard(tokens, req, scope, grant): `grant(row)` runs only for a known token
  // that carries `scope`. Every rejection is a full envelope with the
  // WWW-Authenticate header RFC 6750 asks for.
  guard(tokens, req, scope, grant)::
    local presented = $.bearer(req);
    local matches = std.filter(function(t) t.token == presented, tokens);
    if presented == '' then {
      status: 401,
      headers: { 'WWW-Authenticate': 'Bearer realm="liar"' },
      body: { 'error': 'invalid_request', error_description: 'no bearer token' },
    } else if std.length(matches) == 0 then {
      status: 401,
      headers: { 'WWW-Authenticate': 'Bearer realm="liar", error="invalid_token"' },
      body: { 'error': 'invalid_token' },
    } else if !$.hasScope(matches[0], scope) then {
      status: 403,
      headers: { 'WWW-Authenticate': 'Bearer realm="liar", error="insufficient_scope", scope="%s"' % scope },
      body: { 'error': 'insufficient_scope', scope: scope },
    } else grant(matches[0]),
}
