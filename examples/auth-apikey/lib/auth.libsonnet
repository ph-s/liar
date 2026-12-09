// An API-key check, kept out of the router so the table stays wiring. The
// dataset is passed in, not imported here: the helper is about the
// mechanism, not one file.
{
  // guard(keys, req, grant): calls `grant(row)` with the matched key row ONLY
  // when the request carries a known key, otherwise returns a 401 envelope.
  //
  // `grant` builds the protected body, so it is never constructed for a
  // rejected request -- the check is a wrapper you cannot forget to apply
  // after fetching the data, not a step you write above it: a handler never
  // sees data it has no business holding.
  guard(keys, req, grant)::
    // Header names reach a handler in canonical MIME form: the client
    // sends `X-API-Key`, the handler sees `X-Api-Key`. Reading the wire
    // spelling would make every request look unauthenticated, and nothing
    // would say why: std.get answers its default for a header that is not
    // there.
    //
    // A `?api_key=` query param is also possible (`req.query.api_key`) and is
    // worse: query strings land in access logs and browser history, headers
    // usually do not.
    local presented = std.get(req.headers, 'X-Api-Key', '');
    local matches = std.filter(function(k) k.key == presented, keys);
    if presented == '' then {
      status: 401,
      body: { 'error': 'missing API key', hint: 'send it in the X-API-Key header' },
    } else if std.length(matches) == 0 then {
      status: 401,
      body: { 'error': 'unknown API key' },
    } else grant(matches[0]),
}
