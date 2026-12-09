// Hidden fields one edit from the three liar reads, beside the three themselves
// and the router's own helpers, which are left alone.
{
  store:: {},
  checks:: [],

  check:: ['a check that never runs'],
  stores:: {},
  Store:: {},
  chekcs:: [],
  onerror:: function(e) e,
  on_error:: function(e) e,

  state:: { theme: 'light' },
  helpers:: {},
  storage:: {},

  '/x': { GET: { body: 1 } },
}
