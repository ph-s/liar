# Guide: calling the mock from a browser

A page on one origin, say `http://localhost:3000`, may call the mock on another origin only if
the mock allows it in CORS headers. By default liar allows a page on your own machine (a loopback
address or a `localhost` name), so a dev server needs no setup. A page from any other site gets no
CORS headers, and the browser keeps the answers from it.

<!-- liar:root /home/you/cors -->

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/posts': { GET: { headers: { 'X-Total-Count': '0' }, body: [] } },
}
```

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

A browser first asks whether a call is allowed, with a **preflight**: an `OPTIONS` request that
carries the page's `Origin` and the method it wants. liar answers `204` with the route's methods,
echoes the origin, and allows credentials, so a page that sends cookies is let through too:

<!-- liar:run -->
```sh
$ curl -s -i -X OPTIONS -H 'Origin: http://localhost:3000' -H 'Access-Control-Request-Method: GET' localhost:8080/posts | grep -iE '^(HTTP|access-control|liar)'
HTTP/1.1 204 No Content
Access-Control-Allow-Credentials: true
Access-Control-Allow-Methods: GET, HEAD, OPTIONS
Access-Control-Allow-Origin: http://localhost:3000
Access-Control-Expose-Headers: Liar
Access-Control-Max-Age: 600
Liar: preflight
```

Every other response carries `Access-Control-Allow-Origin` too, **errors included**. A browser
hides the body of a response without it, and an error is when you most want to read the body.

<!-- liar:run -->
```sh
$ curl -s -i -H 'Origin: http://localhost:3000' localhost:8080/nope | grep -iE '^(HTTP|access-control|liar)'
HTTP/1.1 404 Not Found
Access-Control-Allow-Credentials: true
Access-Control-Allow-Origin: http://localhost:3000
Access-Control-Expose-Headers: Liar
Liar: not-found
```

`Access-Control-Expose-Headers` names `Liar`, so the page can tell liar's `404` from a route's
own ([the markers](../reference/router.md#errors-and-the-liar-marker)). It also names every other
header a response carries, so a page reads a total, a `Link` or a cursor as it would from the real
API. It leaves out the headers a page reads anyway (the Fetch standard's safelist, such as
`Content-Type`), `Vary`, `Set-Cookie`, and the CORS headers themselves:

<!-- liar:run -->
```sh
$ curl -s -i -H 'Origin: http://localhost:3000' localhost:8080/posts | grep -iE '^(HTTP|access-control-expose|x-total)'
HTTP/1.1 200 OK
Access-Control-Expose-Headers: Liar, X-Total-Count
X-Total-Count: 0
```

A page from another site gets the same answer with no CORS header, so its browser keeps the
answer from it:

<!-- liar:run -->
```sh
$ curl -s -i -H 'Origin: https://shop.example.com' localhost:8080/posts | grep -iE '^(HTTP|access-control)'
HTTP/1.1 200 OK
```

<!-- liar:stop -->

## Other origins, no CORS, and reaching it from another machine

`--cors-any` answers CORS for a page on every origin, such as a dev server in a sibling container.
It also lets every web page you open read the mock's routes, so use it only while you need it.
`--cors-none` adds no CORS headers, to test your client against a server that does not allow it.

Whatever the flags, `/_liar/` carries no CORS headers, so no page can read or reset the mock's
data. curl and the MCP `store` tool send no `Origin` and are not affected.

`liar serve` listens on `127.0.0.1` only. A phone or another machine on your network needs
`--host 0.0.0.0`. Anyone who can reach the port can then call the mock, and with `-v`, or under
`liar mcp`, the request log keeps `Authorization` headers verbatim.

→ Reference: [`liar serve`](../reference/commands.md#liar-serve).
