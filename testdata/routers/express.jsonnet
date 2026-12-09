// Fixture for the load-time warnings: the two habits an author carries in
// from Express, beside spellings that must stay silent.
{
  // Express's ":id" and "*" are literal path segments here, and "get" is a
  // method literally named "get".
  '/u/:id': { get: { body: 'x' } },
  '/f/*': { GET: { body: 'y' } },
  // Mixed case is the same mistake as lowercase.
  '/orders': { Post: { status: 201, body: null }, DELETE: { status: 204, body: null } },
  // An extension method a real API uses: not a standard method in any casing,
  // so neither spelling is warned about.
  '/cache/{key}': { PURGE: { status: 204, body: null }, purge: { status: 204, body: null } },
  // A literal that merely contains the markers, and a name the fix would
  // otherwise collide with.
  '/v1.0/a:b/{rest}/*': { GET: { body: 'z' } },
}
