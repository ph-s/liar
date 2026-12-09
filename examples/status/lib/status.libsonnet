// The httpstat.us trick in one function: look the code up in the dataset, then
// return the envelope that code implies. Every branch is an ordinary envelope
// -- a redirect is `status` plus a `Location` header, a 204 is a
// bodiless `status`, plain text is a string `body` under a non-JSON
// Content-Type, a slow one is the same envelope plus `delay`. Nothing
// here is a special response type; the envelope already expresses all of
// them.
//
// The dataset is passed in, not imported here, so the helper is about the
// mechanism, not about one file.
local errors = import 'liar/errors.libsonnet';

// The longest `delay` liar waits, in milliseconds: five minutes. A longer one
// is liar's own 500, so a ?sleep= past it is this mock's 400 instead.
local maxSleep = 300000;

// Digits only. std.parseInt raises on anything else, and on a number past 64
// bits, so a query value is checked here, and its length counted, before it is
// ever parsed.
local isDigits(s) = std.length(s) > 0 && std.all([std.member('0123456789', c) for c in std.stringChars(s)]);
local tooSlow(s) =
  std.length(std.lstripChars(s, '0')) > std.length(std.toString(maxSleep)) || std.parseInt(s) > maxSleep;

{
  of(statuses, code, query)::
    // Compared as a string, never parsed: GET /status/abc is a 404 like
    // /status/999, and the dataset is the source of truth for what this mock
    // can return.
    local matches = std.filter(function(s) std.toString(s.code) == code, statuses);
    if std.length(matches) == 0 then errors.notFound404(code)
    else if 'sleep' in query && !isDigits(query.sleep) then
      errors.badRequest400('?sleep=%s is not an integer' % std.escapeStringJson(query.sleep), { param: 'sleep' })
    else if 'sleep' in query && tooSlow(query.sleep) then
      errors.badRequest400('?sleep=%s is more than %d milliseconds, the longest delay liar waits' % [std.escapeStringJson(query.sleep), maxSleep], { param: 'sleep' })
    else
      local s = matches[0];
      local extra = if 'headers' in s then s.headers else {};
      // ?sleep=<ms> becomes the envelope's own `delay`: liar waits that
      // long, after evaluation, before writing whichever response the
      // branches below build -- so a mock of a slow dependency needs no
      // feature beyond this one field.
      local delay = if 'sleep' in query then { delay: std.parseInt(query.sleep) } else {};
      if s.code == 204 || s.code == 304 then
        // 204 and 304 carry no bytes. liar defaults no Content-Type onto a
        // bodiless response, so this branch has to precede the text one -- a
        // declared text/plain here would undo that.
        { status: s.code, headers: extra, body: null } + delay
      else if 'format' in query && query.format == 'text' then
        // A non-JSON Content-Type means `body` must be a string, written
        // through verbatim: "404 Not Found", the way httpstat.us answers.
        {
          status: s.code,
          headers: extra { 'Content-Type': 'text/plain; charset=utf-8' },
          body: std.toString(s.code) + ' ' + s.text,
        } + delay
      else
        { status: s.code, headers: extra, body: s } + delay,
}
