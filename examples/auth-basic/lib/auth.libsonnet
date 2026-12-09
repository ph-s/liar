// HTTP Basic, RFC 7617. The credential is `base64(user:password)` after the
// scheme word. The work here is getting from that string to a principal
// without letting a malformed header become a Jsonnet stack trace.
//
// std.base64Decode RAISES on input that is not valid base64, and Jsonnet has
// no try/catch -- so the string is checked for shape before it is decoded. An
// `Authorization: Basic !!!!` request has to come back a clean 401, not a 500
// with an evaluator trace. Any std function that raises on bad input, such as
// std.parseInt or std.parseJson, needs the same check before a request's value
// reaches it.
local ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=';
local looksBase64(s) =
  std.length(s) > 0
  && std.length(s) % 4 == 0
  && std.length(std.filter(function(c) !std.member(ALPHABET, c), std.stringChars(s))) == 0;

{
  // Sent with every 401. It is what makes a browser show its credential prompt
  // and tells a client library which scheme to retry with. Most hand-written
  // mocks leave it out.
  challenge:: { 'WWW-Authenticate': 'Basic realm="liar", charset="UTF-8"' },

  // guard(users, req, grant): calls `grant(row)` with the matched user row only
  // when the credential decodes to a known user:password pair.
  guard(users, req, grant)::
    local raw = std.get(req.headers, 'Authorization', '');
    local parts = std.splitLimit(raw, ' ', 1);
    local deny(msg) = { status: 401, headers: $.challenge, body: { 'error': msg } };
    if raw == '' then deny('authentication required')
    // RFC 7235: the scheme token is case-insensitive -- `basic` is `Basic`.
    else if std.length(parts) != 2 || std.asciiLower(parts[0]) != 'basic' then
      deny('not an HTTP Basic credential')
    else if !looksBase64(parts[1]) then deny('credential is not valid base64')
    else
      local decoded = std.base64Decode(parts[1]);
      // Split on the FIRST colon only: a password may contain colons, a
      // username may not (RFC 7617).
      local pair = std.splitLimit(decoded, ':', 1);
      local matches =
        if std.length(pair) != 2 then []
        else std.filter(function(u) u.user == pair[0] && u.password == pair[1], users);
      if std.length(matches) == 0 then deny('invalid username or password')
      else grant(matches[0]),
}
