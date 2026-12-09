// URLs, for a cursor, a redirect or a link a response builds from a request.
//
//   local url = import 'liar/url.libsonnet';
//   url.build({ scheme: 'https', host: 'api.example.com', path: '/items', query: { cursor: 'abc', limit: 10 } })
//
// This ships inside the binary as `import 'liar/url.libsonnet'` and is optional, like the other
// libraries.
{
  // s as { scheme, host, port, path, query, fragment }: each a string, '' when absent, path and
  // fragment decoded, and query as { name: [values] }, '+' read as a space.
  parse(s):: std.native('url.parse')(s),

  // The URL of parts, any of url.parse's fields; query values may be strings, numbers or arrays
  // of them, and are written sorted by name.
  build(parts):: std.native('url.build')(parts),

  // s with every byte but letters, digits and -._~ escaped, a space as %20: safe in a path
  // segment, a query name or value, and a fragment.
  encode(s):: std.native('url.encode')(s),

  // %XX sequences decoded; a '+' stays a '+'.
  decode(s):: std.native('url.decode')(s),

  // Whether s is an absolute http or https URL with a host, the URL a `send` takes; false for
  // anything that is not a string. Sending to a URL that is not one is the route's 500, so a
  // route that sends where a request says can leave out what this refuses.
  isHttp(s):: std.native('url.isHttp')(s),
}
