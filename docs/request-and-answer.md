# The request and the answer

A route that is a function is given the request, and returns the answer. This page shows what the
request holds, what an answer can say, and how liar picks the route.

<!-- liar:root /home/you/hello -->

## The request

The quickest way to see the request is a route that answers with it. In an empty folder, create
`liar.jsonnet`:

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/echo/{name}': {
    POST(req): { body: req },
  },
}
```

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

Send it a request with a path segment, a query, a header and a JSON body. `jq` picks out the
parts a route reads most:

<!-- liar:run -->
```sh
$ curl -s 'localhost:8080/echo/alice?page=2' -H 'User-Agent: curl' -H 'Content-Type: application/json' -d '{"note":"hi"}' | jq '{method, path, query, headers, body}'
{
  "method": "POST",
  "path": {
    "name": "alice"
  },
  "query": {
    "page": "2"
  },
  "headers": {
    "Accept": "*/*",
    "Content-Length": "13",
    "Content-Type": "application/json",
    "User-Agent": "curl"
  },
  "body": {
    "note": "hi"
  }
}
```

<!-- liar:stop -->

- `req.path` holds what each `{name}` in the pattern matched. It is always a string, so
  `/users/7` gives `"7"`, not `7`.
- `req.query` and `req.headers` hold strings too. A name sent more than once holds its first value.
- `req.body` is the parsed JSON when the request says its body is JSON, the text otherwise, and
  `null` when there is none.

The request holds a few more fields, such as its cookies and the pattern that matched. [The
request](reference/router.md#the-request) lists them all. `liar init echo` copies a mock that
answers every path this way.

## The answer

A route answers with an object called the **envelope**. Three of its fields come up all the time:

- `status`: the HTTP status, `200` when left out;
- `headers`: the response headers, each a string;
- `body`: what to send, as JSON unless a `Content-Type` header says otherwise.

The body is always named, so a body with a `status` field of its own is still just a body: liar
never guesses which is which. Replace `liar.jsonnet` with a mock of users:

<!-- liar:write liar.jsonnet -->
```jsonnet
local users = [
  { id: 1, name: 'Alice' },
  { id: 2, name: 'Bob' },
];

{
  '/users/me': {
    GET: { body: users[0] },
  },
  '/users/{id}': {
    GET(req):
      local found = [u for u in users if std.toString(u.id) == req.path.id];
      if found == []
      then { status: 404, body: { message: 'no user ' + req.path.id } }
      else { body: found[0] },
    DELETE(req): { status: 204, body: null },
  },
  '/slow': {
    GET: { status: 202, headers: { 'Retry-After': '5' }, body: { queued: true }, delay: 500 },
  },
}
```

`GET /users/{id}` looks for the user whose `id` is the one in the path, and answers `404` when
there is none. [Jsonnet for mocks](jsonnet.md) explains each part of that code. `/slow` answers
after half a second: `delay` is one of the envelope's other fields.

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/users/2
{"id":2,"name":"Bob"}
$ curl -s -w '\nstatus %{http_code}\n' localhost:8080/users/9
{"message":"no user 9"}
status 404
$ curl -s -i localhost:8080/slow | grep -E '^(HTTP|Retry|\{)'
HTTP/1.1 202 Accepted
Retry-After: 5
{"queued":true}
```

The envelope has a few more fields, and each has a page of its own: `store`
remembers what a client writes ([Remembering what a client writes](guides/writes.md)), `stream`
answers in pieces, `send` calls back, and `proxy` passes a request on to a real server. [The
envelope](reference/router.md#the-envelope) lists them all.

## How liar picks a route

`liar routes` lists the routes in the order liar tries them:

<!-- liar:run -->
```sh
$ liar routes
GET     /users/me
DELETE  /users/{id}
GET     /users/{id}
GET     /slow
```

`/users/me` comes before `/users/{id}`, because a fixed segment beats a parameter. So
`GET /users/me` gets Alice, and not a search for a user whose id is `me`:

<!-- liar:run -->
```sh
$ curl -s localhost:8080/users/me
{"id":1,"name":"Alice"}
```

When no route matches, or the route has no such method, liar answers itself. A `Liar` header in
the answer says why. A test can tell that apart from a `404` your mock chose to send:

<!-- liar:run -->
```sh
$ curl -s -i localhost:8080/nothing | grep -E '^(HTTP|Liar)'
HTTP/1.1 404 Not Found
Liar: not-found
$ curl -s -i -X PUT localhost:8080/users/2 | grep -E '^(HTTP|Liar)'
HTTP/1.1 405 Method Not Allowed
Liar: method-not-allowed
```

<!-- liar:stop -->

[Path patterns](reference/router.md#path-patterns) has the rest: a `{path...}` that matches
several segments, and what happens to a trailing slash.

## Where next

[Jsonnet for mocks](jsonnet.md): the language a route is written in.
