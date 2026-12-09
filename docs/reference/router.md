# Reference: the router

What a liar file holds, what a route is given and what it answers. The commands are in
[Commands](commands.md), and the `liar/` libraries in [The built-ins](builtins.md).

<!-- liar:root /home/you/probe -->

## The route table

A router is a Jsonnet file, `liar.jsonnet`, or a plain JSON one, `liar.json`. It is an object:
each key is a path pattern, and each value maps an HTTP method to what it answers. A method's
value is either the answer, the same for every request, or a function of the request
(`GET(req): …`):

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/users/me': { GET: { body: 'me' } },
  '/users/{id}': { GET(req): { body: req.path.id } },
  '/files/{path...}': { GET(req): { body: req.path.path } },
}
```

<!-- liar:run -->
```sh
$ liar routes
GET  /users/me
GET  /users/{id}
GET  /files/{path...}
```

`liar routes` prints the table in the order a request's path is tried.

### Path patterns

| segment | matches |
|---|---|
| `users` | that text, exactly |
| `{id}` | any one segment, given to the route as `req.path.id`, always a string |
| `{path...}` | one or more remaining segments; it must be the last segment |

A literal segment beats a parameter, and a parameter beats a wildcard, so `GET /users/me`
reaches `/users/me`. Two patterns that tie, such as `/a/{x}` and `/a/{y}`, are an error when the
file loads. One trailing slash is ignored.

A route answers the methods it declares, and `HEAD` from its `GET`. Any other method is liar's
`405`, and a path no pattern matches is liar's `404`.

### A static route is built once per VM

A route that is a value is computed once and then reused. A route that is a function runs on
every request. So a route that reads the written data, or the clock under `--clock real`, must
be a function: written as a value, it answers a `500` that says so.

### Habits from another router, caught at load

liar warns when the file loads about a pattern written as Express writes it (`/users/:id`,
`/files/*`), a method in lower case (`get`), and a hidden field one letter away from `store::`,
`checks::` or `onError::`. The router still loads; `liar check` exits `3` on a warning.

### The hidden fields

liar reads three hidden fields, and each is optional. Two colons keep them out of the route
table:

| field | value | example |
|---|---|---|
| `store::` | where the written data starts: collections, each mapping a record's key to the record ([the guide](../guides/writes.md)) | `{ notes: { '1': { id: 1 } } }` |
| `checks::` | an array of strings, each a problem in the data | `['users.json[1]: a user needs a name']` |
| `onError::` | a function that gives liar's own errors your API's shape ([below](#your-apis-error-shape-onerror)) | `function(e) { body: { code: e.marker } }` |

### Checks: what the data is checked against

Each time the router loads, liar prints each string of `checks::` as a warning, and `liar check`
exits `3` on one. `liar import` writes checks for every record in `data/`
([checking the records](framework.md#checking-the-records)).

## The envelope

What a method answers is an **envelope**:

<!-- schema-fields router.schema.json#/$defs/envelope -->
| field | type | meaning | example |
|---|---|---|---|
| `status` | integer, 200 to 599 | the HTTP status; 200 when left out | `201` |
| `headers` | object | the response headers; every value is a string | `{ "Location": "/users/7" }` |
| `body` | any JSON value | what to send, and `null` sends the JSON value `null`; required unless `stream` or `proxy` is given | `{ "id": 7 }` |
| `stream` | array of objects | in place of `body`; a list of chunks. Each is sent after its own delay. It needs a `Content-Type`, and a status other than 204, 205 or 304 | `[{ "data": "hello" }]` |
| `delay` | integer, 0 to 300000 | milliseconds to wait before sending the response; 0 when left out, and at most five minutes. A value outside the range is a `500` marked `config-error` | `250` |
| `store` | object | what to change in the data clients have written: each collection maps a record's key to the new record. A `null` record deletes the key | `{ "users": { "7": { "id": 7 }, "8": null } }` |
| `send` | array of objects | requests to send, in order, once the response is written | `[{ "url": "http://localhost:3000/hooks" }]` |
| `proxy` | string | the server to forward the request to, an absolute `http` or `https` URL. No other field may be beside it | `"http://localhost:5173"` |
<!-- /schema-fields -->

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  store:: { users: {} },
  '/users': {
    POST(req): {
      status: 201,
      headers: { Location: '/users/7' },
      body: { id: 7, name: req.body.name },
      delay: 50,
      store: { users: { '7': { id: 7, name: req.body.name } } },
    },
  },
}
```

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s -i localhost:8080/users -H 'Content-Type: application/json' -d '{"name":"alice"}' | grep -E '^(HTTP|Location|\{)'
HTTP/1.1 201 Created
Location: /users/7
{"id":7,"name":"alice"}
```

<!-- liar:stop -->

With no `Content-Type`, or a JSON one, `body` is sent as JSON. With any other, `body` must be a
string, and is sent as it is. A redirect is a status and a `Location`. An envelope with a field it
does not know is a `500` that names the route.

### Streaming a response: `stream`

`stream` sends a response in pieces. Each piece waits for its own `delay`. Its `Content-Type` says
how: `text/event-stream` sends each chunk as a server-sent event, `application/x-ndjson` as a line
of JSON, and any other type sends each chunk's `data`, a string, as it is. A chunk:

<!-- schema-fields router.schema.json#/$defs/chunk -->
| field | type | meaning | example |
|---|---|---|---|
| `data` | any JSON value | what the chunk sends; required, except under `text/event-stream` in a chunk with a `comment`, `id` or `retry` | `{ "n": 1 }` |
| `delay` | integer, 0 to 300000 | milliseconds to wait before sending this chunk; 0 when left out | `100` |
| `event` | string | only under `text/event-stream`: the event's type, on one line | `"tick"` |
| `id` | string | only under `text/event-stream`: the event's id, on one line | `"1"` |
| `retry` | integer, 0 to 2147483647 | only under `text/event-stream`: how many milliseconds a client waits before it reconnects | `5000` |
| `comment` | string | only under `text/event-stream`: text the client skips, written first; a chunk that is only a comment is a heartbeat | `"still here"` |
<!-- /schema-fields -->

`examples/llm-frontend/` streams a chat model's answer.

### Remembering a write: `store`

`store` changes the data later requests read: each collection maps a key to the new record, and
`null` deletes the key. It is applied only if the whole response renders.
[Remembering what a client writes](../guides/writes.md) is the guide.

### Calling back: `send`

`send` lists requests liar makes once the response is written, such as a webhook. Each entry:

<!-- schema-fields router.schema.json#/$defs/send -->
| field | type | meaning | example |
|---|---|---|---|
| `url` | string | required; where to send it, an absolute `http` or `https` URL | `"http://localhost:3000/hooks"` |
| `method` | string | the HTTP method; `POST` when left out | `"PUT"` |
| `headers` | object | the request headers; every value is a string | `{ "X-Event": "job.done" }` |
| `body` | any JSON value | written as a response's body is, JSON unless `Content-Type` says otherwise; no body when left out | `{ "id": "job-1" }` |
| `delay` | integer, 0 to 300000 | milliseconds to wait before sending it, counted from the request before it; 0 when left out | `100` |
<!-- /schema-fields -->

A `send` reaches only your own machine unless `--send-to` or `--send-to-any` allows more
([`liar serve`](commands.md#liar-serve)). What the listener answers is shown in the log, and
never read by a route.

### Forwarding a request: `proxy`

`{ proxy: URL }` sends the request on to another server, and its answer is the response, marked
`Liar: proxied`. The request's path and query are added to the URL. Nothing else may be beside
`proxy`:

```jsonnet
{
  '/api/posts': { GET: { body: [] } },
  '/{rest...}': { GET: { proxy: 'http://localhost:5173' } },
}
```

`/api/posts` is the mock's, and every other path goes to the dev server. A server that cannot be
reached is a `502`. [Calling the mock from a browser](../guides/browser.md) uses it.

## The request

A route that is a function is given the request, `req`:

<!-- schema-fields request.schema.json# req. -->
| field | type | meaning | example |
|---|---|---|---|
| `req.method` | string | the method, `HEAD` included when a `GET` route answers it | `"POST"` |
| `req.host` | string | the host name the client used, lowercased and without a port | `"billing.example.com"` |
| `req.authority` | string | the `Host` header as the client sent it, lowercased, with its port and an IPv6 address's brackets | `"localhost:8080"` |
| `req.scheme` | `http`, `https` | `https` when the client connected over TLS, otherwise `http` | `"http"` |
| `req.target` | string | the path and query string as the client sent them, still escaped, ready for a `Location` header | `"/users/a%2Fb?page=2"` |
| `req.route` | string | the pattern that matched, as the liar file spells it | `"/users/{id}"` |
| `req.path` | object | the parameters the pattern captured, by name; each is a string | `{ "id": "a/b" }` |
| `req.query` | object | the query string as strings; the first value wins | `{ "page": "2" }` |
| `req.queryAll` | object | the same, with every value | `{ "tag": ["a", "b"] }` |
| `req.headers` | object | request headers as strings, keyed as `Content-Type`; the first value wins | `{ "Accept": "text/html" }` |
| `req.headersAll` | object | the same, with every value | `{ "Accept": ["text/html", "text/plain"] }` |
| `req.cookies` | object | the cookies, by name; the first value wins. Every value is still in `req.headersAll.Cookie` | `{ "theme": "dark" }` |
| `req.body` | any JSON value | the parsed value under a JSON `Content-Type`, the text under any other, and `null` when the request has no body | `{ "qty": 2 }` |
| `req.count` | object | this request's number among those that reached a route. A `404`, `405`, `400` or `413` takes no number | `{ "server": 7, "route": 3, "method": 2 }` |
<!-- /schema-fields -->

<!-- schema-fields request.schema.json#/$defs/count req.count. -->
| field | type | meaning | example |
|---|---|---|---|
| `req.count.server` | integer, 1 or more | its number among the requests that reached any route | `7` |
| `req.count.route` | integer, 1 or more | its number among the requests that reached this pattern | `3` |
| `req.count.method` | integer, 1 or more | its number among the requests that reached this pattern with this method | `2` |
<!-- /schema-fields -->

`req.store` is the data clients have written so far. It is hidden, so `body: req` leaves it
out. [The request and the answer](../request-and-answer.md) shows `req` for a real request.

A body over 1 MiB is liar's `413`, and a body that is not valid JSON under a JSON `Content-Type`,
or not UTF-8, is liar's `400`.

## The reserved path `/_liar/`

liar answers `/_liar/store` itself: `GET` is the data the mock holds, and `DELETE` puts it back
to `store::`. No route may be declared under `/_liar/`.

```sh
curl localhost:8080/_liar/store
curl -X DELETE localhost:8080/_liar/store
```

## Errors and the `Liar` marker

Every response liar makes itself carries a `Liar` header. **A response with no `Liar` header came
from your liar file**, so a test can tell your route's `404` from liar's.

| `Liar` | status | when |
|---|---|---|
| `not-found` | 404 | no pattern matches the path |
| `method-not-allowed` | 405 | the path matches and the method is not declared |
| `bad-request` | 400 | the body is not valid JSON under a JSON `Content-Type`, or not UTF-8 |
| `too-large` | 413 | the body is over 1 MiB |
| `config-error` | 500 | the router or a route is broken; the body is Jsonnet's error |
| `rejected` | 500 | a route refused the request with [`http.reject`](builtins.md#liarhttplibsonnet) |
| `internal-error` | 500 | liar itself failed: a bug to report |
| `timeout` | 504 | a route ran past `--timeout` |
| `preflight` | 204 | the answer to a CORS preflight |
| `proxied` | the upstream's | the answer of a `proxy` route |
| `bad-gateway` | 502 | a `proxy` route's server could not be reached |
| `store` | 200 | the answer of `/_liar/store` |

liar's `400`, `404`, `405`, `413`, `502` and `504` are Problem Details (RFC 9457). A `404` also
names the patterns nearest the path:

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/users': { GET: { body: [] } },
}
```

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/api/users
{"detail":"no route matches GET /api/users","nearest":["/users"],"status":404,"title":"Not Found","type":"about:blank"}
```

<!-- liar:stop -->

### Your API's error shape: `onError::`

`onError::` answers liar's `400`, `404`, `405` and `413` in your API's shape. The status and the
`Liar` header stay liar's:

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  onError:: function(e) { body: { code: e.marker, message: e.message } },
  '/users': { GET: { body: [] } },
}
```

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/nope
{"code":"not-found","message":"no route matches GET /nope"}
```

<!-- liar:stop -->

The function is given:

<!-- schema-fields router.schema.json#/$defs/error e. -->
| field | type | meaning | example |
|---|---|---|---|
| `e.marker` | `bad-request`, `not-found`, `method-not-allowed`, `too-large` | the value of the `Liar` header | `"not-found"` |
| `e.status` | `400`, `404`, `405`, `413` | the status liar answers with | `404` |
| `e.message` | string | liar's own text, the `detail` that the answer replaces | `"no route matches GET /user"` |
| `e.method` | string | the request's method | `"GET"` |
| `e.path` | string | the request's path | `"/user"` |
| `e.nearest` | array of strings | only on a `404`: up to three patterns nearest the path, closest first | `["/users"]` |
| `e.allow` | array of strings | only on a `405`: the methods the route allows, sorted | `["GET", "HEAD"]` |
| `e.limit` | integer | only on a `413`: the largest body liar reads, in bytes | `1048576` |
<!-- /schema-fields -->

It returns `{ body, headers }`. If it fails, liar answers with its own body.

## The JSON Schemas

[`router.schema.json`](https://github.com/ph-s/liar/blob/main/schema/router.schema.json)
describes a `liar.json` and what a route answers, and
[`request.schema.json`](https://github.com/ph-s/liar/blob/main/schema/request.schema.json)
describes `req`. Map a `liar.json` to the first in your editor's settings.
