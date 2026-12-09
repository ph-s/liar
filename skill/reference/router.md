# Reference: the liar file

The shape `liar.jsonnet` takes, the envelope every route returns, everything the request object
(`req`) carries, how a route writes data a later request reads, liar's own errors in your API's shape, how to test a route without a
server, the libraries for timestamps, ids, tokens and links, and the Jsonnet habits from other languages that fail here. `SKILL.md` points here instead of carrying this on every turn. Before you
write your first route, read this page once, with `liar docs router` or the MCP `docs` tool.

<!-- liar:root /home/you/mock -->

## The liar file

`liar.jsonnet` evaluates to an object. Each key is a path pattern; each value maps a method to
an **envelope**. A method's value is either a plain object (the same answer every time) or a
function of the request, called on every request. Put fixture data in its own file. JSON is a
subset of Jsonnet, so a data file needs no adapter and no format of its own. `import` reads it as a
value:

<!-- liar:write users.json -->
```json
[
  { "id": 1, "name": "Alice Archer", "email": "alice@example.com" },
  { "id": 2, "name": "Bob Baker", "email": "bob@example.com" }
]
```

<!-- liar:write liar.jsonnet -->
```jsonnet
local errors = import 'liar/errors.libsonnet';
local users = import 'users.json';

{
  '/health': { GET: { body: { status: 'ok' } } },

  '/users': { GET: { body: users } },

  '/users/{id}': {
    GET(req):
      local found = [u for u in users if std.toString(u.id) == req.path.id];
      if std.length(found) == 0
      then errors.notFound404(req.path.id)
      else { body: found[0] },
  },

  '/widgets': {
    POST(req): { status: 201, body: { id: 'w1', name: req.body.name } },
  },

  '/account': {
    GET(req):
      if std.get(req.headers, 'Authorization', '') == 'Bearer s3cret'
      then { body: { plan: 'pro' } }
      else errors.unauthorized401(),
  },

  '/plain': { GET: { headers: { 'Content-Type': 'text/plain' }, body: 'hello' } },
}
```

A path parameter is **always a string**, which is why `/users/{id}` compares
`std.toString(u.id)` rather than the number in the file. That mismatch is the one that silently
404s.

Any method name routes: `GET`, `POST`, `DELETE`, `QUERY`, an extension method a real API uses. A
method the route does not declare is a `405`, not a load error. `QUERY` is a search sent with a
body, read on `req.body`; `HEAD` is answered from `GET` only.

## The request object

`{id}` binds a path segment by name, always as a string, on `req.path`. The request also carries
`req.method`, `req.query`, `req.headers` and `req.body` (decoded JSON), plus `req.queryAll` and
`req.headersAll` when a key repeats. `req.host` is the host name the client used, lowercased and
without a port, for a router that answers several names pointed at it (`--tls-ca` signs a
certificate for each). `req.authority` is the `Host` header as sent, lowercased, port kept
(`localhost:8080`), so `req.scheme + '://' + req.authority + '/users/7'` is an absolute link back to
the mock on any port. `req.scheme` is `http` or `https`, `req.target` the path and query as sent
(still escaped, ready for a `Location` header), `req.route` the pattern that matched, and
`req.cookies` the cookies by name, first value winning.

`req.count` is `{ server, route, method }`: the request's number, from 1, among those that reached
any route, this pattern, and this pattern with this method. It is how a route fails on a schedule
(`if req.count.route % 3 == 0 then { status: 503, body: null } else ...`) instead of keeping a
counter in the store. A `404`, `405`, `400` or `413` takes no number. The numbers start again when
the server restarts or a reload changes the initial store, and concurrent clients race for them.

Header names arrive in canonical form (`Authorization`, `Content-Type`), and a header or query
key the request did not send is absent from the object rather than empty, which is why `/account`
reads it with `std.get(..., '')` instead of `req.headers.Authorization`. That is all bearer auth
takes: compare the header, and return `errors.unauthorized401()` when it does not match.

## The envelope, and `Content-Type`

An envelope is `{ status, headers, body, delay, store }`: `status` defaults to 200, `body` is required
(`null` sends the JSON value `null`), and `delay` in milliseconds makes the response slow without
touching evaluation. `headers`' `Content-Type` decides how `body` is written: with none, or a
JSON one, `body` is JSON-encoded; with any other, `body` must already be a string and is sent
as-is.

For a response sent in pieces (server-sent events, NDJSON, text that arrives as it is written),
answer `stream` in place of `body`: a list of chunks `{ data, delay }`, each sent and flushed after
its own `delay` in milliseconds, with `event`, `id`, `retry` and `comment` too under
`text/event-stream` (a chunk with no `data` dispatches no event: a `comment` alone is a
heartbeat, and a `retry` or `id` alone updates the client). `retry` is at most 2147483647
milliseconds, and `event`, `id` and `comment` are strings, never `null`. Until a stream ends, the
MCP `log` tool lists it under `open`, with how many chunks went out, and not as an entry. A
stream needs a `Content-Type`: under `text/event-stream` each chunk is one event (a string `data`
as it is, any other value as JSON), under `application/x-ndjson` each `data` is one line of JSON,
and under any other type each `data` is a string sent as it is. `examples/llm-frontend` streams a chat
model's reply both ways.

To call a client back after answering, as a webhook does, add `send` beside the rest of the
envelope: a list of requests `{ url, method, headers, body, delay }`, `url` required and
`method` `POST` when left out, a `body` written as a response body is (JSON unless
`Content-Type` says otherwise). They go once the response is written, one after another, each
after its own `delay`; nothing is sent if the response was not, and nothing is retried. Only a
loopback host is reached unless liar runs with `--send-to host[:port]` or `--send-to-any`; any
other is refused with a warning naming the flag. Beyond loopback, it and a `proxy` go through
`HTTP_PROXY`/`HTTPS_PROXY`. The MCP `log` tool lists each as an entry marked
`sent`, with what the listener answered (`sent.error` when nothing did). A `proxy` route has no
`send`. `examples/component-test` sends a payment's webhook. `liar import` sends a spec's callbacks
this way after a success, listed in the route's `callbacks:`, and writes its webhooks as functions
in `lib/webhooks.libsonnet` that a route sends with `send: [webhooks.<name>(url)]`.

In place of an envelope a method may answer `{ proxy: 'http://localhost:5173' }`, with no
other field. The request is forwarded there, with its path and query appended, and the
upstream's answer comes back marked `Liar: proxied`; an unreachable upstream is a 502 marked
`bad-gateway`. Routing decides what is forwarded, so `'/{rest...}': { GET: { proxy: url } }`
sends every path no more specific route claims. The upstream's certificate is not checked.

`liar/errors.libsonnet` is a whole envelope per status, so you rarely write an error by hand.
Each helper is named for its code and returns Problem Details (RFC 9457) as
`application/problem+json`, `{ type, title, status, detail }`; some add a member of their own, as
`notFound404` adds `id` below:

<!-- liar:write errors.jsonnet -->
```jsonnet
local errors = import 'liar/errors.libsonnet';

{ notFound: errors.notFound404('9'), unauthorized: errors.unauthorized401() }
```

<!-- liar:run -->
```sh
$ liar eval errors.jsonnet
{
  "notFound": {
    "body": {
      "detail": "not found",
      "id": "9",
      "status": 404,
      "title": "Not Found",
      "type": "about:blank"
    },
    "headers": {
      "Content-Type": "application/problem+json"
    },
    "status": 404
  },
  "unauthorized": {
    "body": {
      "detail": "authentication required",
      "status": 401,
      "title": "Unauthorized",
      "type": "about:blank"
    },
    "headers": {
      "Content-Type": "application/problem+json"
    },
    "status": 401
  }
}
```

There is one per final status. To see one without starting a server, run `liar eval`. `liar eval` on a file containing `std.objectFields(import 'liar/errors.libsonnet')`
lists them all. Every 4xx and 5xx helper takes `(message, extra={})` with a default message
(`errors.forbidden403()`, `errors.forbidden403('not yours')`), except two that need their
arguments: `errors.badRequest400(message)` and `errors.notFound404(id)`. Called bare, they
fail with `Missing argument: message` and `Missing argument: id`. A 2xx helper takes the `body`,
and a redirect takes the `location`.

## Remembering a write

A mock answers a `POST` and the next `GET` should see it. Three pieces, all in the liar file,
and nothing on disk: `store::` is the data at startup (a hidden field, two colons, so not a
route), `req.store` is what a route reads, and `store` in an envelope is what it writes. A
restart puts the data back; an edit to the router keeps it unless `store::` changed.

<!-- liar:write tasks/liar.jsonnet -->
```jsonnet
local api = import 'liar/api.libsonnet';
local errors = import 'liar/errors.libsonnet';
local store = import 'liar/store.libsonnet';

local tasks = api.stored('tasks');  // key 'id'; transform=function(req, body) ... reshapes a write

{
  store:: { tasks: api.index([{ id: 1, title: 'first' }], 'id') },

  // list, create (201, id minted), then read, replace, merge-patch, delete; 404 when missing
  '/tasks': api.list(tasks) + api.create(tasks),
  '/tasks/{id}': api.one(tasks) + api.replace(tasks) + api.patch(tasks) + api.remove(tasks),

  // anything else is a route that returns its own write: { collection: { key: record } },
  // a null record deletes the key, and every key in one answer is applied together or not at all
  '/tasks/{id}/done': {
    POST(req):
      local t = store.get('tasks', req.path.id);  // one record or null; req.store.tasks[id] works too
      if t == null then errors.notFound404(req.path.id)
      else
        local done = t { done: true };
        { body: done, store: { tasks: { [req.path.id]: done } } },
  },
}
```

<!-- liar:run -->
```sh
$ liar routes tasks/liar.jsonnet
POST    /tasks/{id}/done
DELETE  /tasks/{id}
GET     /tasks/{id}
PATCH   /tasks/{id}
PUT     /tasks/{id}
GET     /tasks
POST    /tasks
```

A write is applied only once the response has validated, so a body that fails to render writes
nothing. liar applies a `store` at any status: a route that refuses a request leaves `store` out
of its answer. Writing to a collection `store::` does not declare is a `500` that lists the
ones that do. liar answers `GET /_liar/store` with the data as it stands and `DELETE /_liar/store`
by putting it back to `store::`, `req.count` and the next ids with it; `curl` sends them from a
shell, and the MCP `store` tool from a session. Everything under `/_liar/` is liar's: a router that declares a
pattern there does not load, and no route sees a request there.
`req.store.tasks` converts the whole collection on every request. For a large collection, use
`store.get('tasks', id)`, `store.rows('tasks')` and `store.nextId('tasks')` from
`liar/store.libsonnet`, which do not. To list it, use `api.list` over `api.stored`, which filters
and pages in Go. `store.nextId` never hands out an id a delete freed. The full
guide is [Remembering what a client writes](https://liar.ph-s.ch/docs/guides/writes.html).

## Checking what a route serves from

`checks::` (hidden, two colons) is a list of strings, each a problem in the data the router
serves from. `serve` prints each as `liar: warning: …` every time the router loads, `liar check`
prints them and exits `3`, and the MCP `routes` tool returns them. Only that field is evaluated,
so a broken check is one warning and the routes keep serving.

```jsonnet
local users = import 'users.json';
{
  checks:: ['users.json[%d]: a user needs a name' % i
            for i in std.range(0, std.length(users) - 1) if !std.objectHas(users[i], 'name')],
  '/users': { GET: { body: users } },
}
```

An imported mock's `lib/check.libsonnet` is one: it checks every record in `data/`.

## Your API's error shape: `onError::`

liar answers some requests itself, before any route runs, as Problem Details: a malformed body
that is not valid JSON (`400`, `Liar: bad-request`), a path no route matches (`404`,
`not-found`), a method the route does not declare (`405`, `method-not-allowed`, with `Allow`), and
a body past 1 MiB (`413`, `too-large`). No route can catch them, but the router's hidden
`onError::` gives them the API's error shape: a function of `{ marker, status, message, method,
path }` (plus `nearest`, `allow` or `limit`) returning `{ body, headers }`, e.g.
`onError:: function(e) { body: { code: e.marker, message: e.message } }`. Status and `Liar`
stay liar's. `liar import` writes one when the spec's errors share a schema.

## Testing a route without a server

`liar eval liar.jsonnet` works only while every route is a plain object. Once a route is a
function of `req`, there is no JSON to print:

<!-- liar:run -->
```sh
$ liar eval liar.jsonnet; echo $?
RUNTIME ERROR: couldn't manifest function as JSON
	Field "GET"	
	Field "/account"	
	During manifestation	

3
```

Call the route instead. Import the liar file. Pass a request with only the fields that the route
reads. Jsonnet evaluates lazily, so the route needs nothing else:

<!-- liar:write check.jsonnet -->
```jsonnet
local router = import 'liar.jsonnet';

{
  found: router['/users/{id}'].GET({ path: { id: '2' } }),
  missing: router['/users/{id}'].GET({ path: { id: '99' } }),
  noToken: router['/account'].GET({ headers: {} }),
}
```

<!-- liar:run -->
```sh
$ liar eval check.jsonnet
{
  "found": {
    "body": {
      "email": "bob@example.com",
      "id": 2,
      "name": "Bob Baker"
    }
  },
  "missing": {
    "body": {
      "detail": "not found",
      "id": "99",
      "status": 404,
      "title": "Not Found",
      "type": "about:blank"
    },
    "headers": {
      "Content-Type": "application/problem+json"
    },
    "status": 404
  },
  "noToken": {
    "body": {
      "detail": "authentication required",
      "status": 401,
      "title": "Unauthorized",
      "type": "about:blank"
    },
    "headers": {
      "Content-Type": "application/problem+json"
    },
    "status": 401
  }
}
```

That is a route's envelope, before liar serves it: the fastest way to test a helper or a branch
while you write it. It is not what a client sees. To test routing and the served response, use
`liar routes` and a request.

## Timestamps, ids, tokens and links

Jsonnet has no clock, no UUID, no HMAC and no URL parser. liar ships each as a library:

| library | members | for |
|---|---|---|
| `liar/time.libsonnet` | `time.now()`, `time.parse(s, layout=null)`, `time.format(t, layout=null)`, `time.add(t, duration)`, `time.diff(a, b)`, `time.unix(t)`, `time.fromUnix(n)` | `createdAt`, `expiresAt`, `Last-Modified` (layout `'http'`) |
| `liar/uuid.libsonnet` | `uuid.v4(seed)`, `uuid.v5(namespace, name)`, `uuid.namespace` | uuid-typed ids, the same for the same seed |
| `liar/crypto.libsonnet` | `crypto.hmac(alg, key, message)` → `{ hex, base64, base64url }` | webhook signatures |
| `liar/jwt.libsonnet` | `jwt.sign(claims, key, alg, header={})`, `jwt.decode(token)`, `jwt.verify(token, key, algs)` | bearer tokens: HS256/384/512, RS*, ES*, EdDSA |
| `liar/url.libsonnet` | `url.parse(s)`, `url.build(parts)`, `url.encode(s)`, `url.decode(s)` | cursors, redirects, links |

An instant is an RFC 3339 string in UTC. A duration is `'1h30m'`, `'-24h'` or a number of
seconds; there is no `d`, so write a day as `'24h'`.

**The clock is frozen.** `time.now()` is `2025-04-01T12:34:56Z` on every run, so a mock answers
the same bytes every time. For another instant, pass `--clock 2030-06-01T12:00:00Z`. For the
moment liar started, pass `--clock start`. For the machine's clock, pass `--clock real`. The mock
then no longer answers the same bytes. `jwt.verify` checks `exp` and `nbf` against the same clock, so a token a
real server issued today is not expired to the mock.

`jwt.verify` and `jwt.decode` never raise for a bad token: they answer `{ ok: false, reason }`, so
the route can answer `401`. Read `v.reason`, not `v.error`, which does not parse: `error` is a
keyword.

<!-- liar:write tokens.jsonnet -->
```jsonnet
local jwt = import 'liar/jwt.libsonnet';
local time = import 'liar/time.libsonnet';
local uuid = import 'liar/uuid.libsonnet';

local token = jwt.sign({ sub: 'u1', exp: time.unix(time.add(time.now(), '1h')) }, 'secret', 'HS256');
{
  id: uuid.v4('order-1'),
  createdAt: time.now(),
  ok: jwt.verify(token, 'secret', ['HS256']).ok,
  wrongKey: jwt.verify(token, 'other', ['HS256']).reason,
}
```

<!-- liar:run -->
```sh
$ liar eval tokens.jsonnet
{
  "createdAt": "2025-04-01T12:34:56Z",
  "id": "6e7f85a9-d0fe-4b5d-bb50-4c6f2991d744",
  "ok": true,
  "wrongKey": "bad signature"
}
```

## Jsonnet habits that fail here

**`std.sort` takes a key function, not a comparator.** A function of two arguments is the habit
from JavaScript, Python 2 and Go, and it fails:

<!-- liar:write sort.jsonnet -->
```jsonnet
std.sort([3, 1, 2], function(a, b) a < b)
```

<!-- liar:run -->
```sh
$ liar eval sort.jsonnet; echo $?
RUNTIME ERROR: Missing argument: b
	/home/you/mock/sort.jsonnet:1:1-42	$
	<liar:eval>:1:1-37	$
	During evaluation	

3
```

The key is compared ascending, and an array key is compared element by element. To sort a number
descending, negate it. To break ties, put the id after it. A string cannot be negated, so turn a
`YYYY-MM-DD` date into a number first. Or sort rows with `api.sortBy` from `liar/api.libsonnet`. It
takes field names in order. Put `-` before a name to sort it descending, strings included. Rows
equal on every key keep the order they came in.

<!-- liar:write sort.jsonnet -->
```jsonnet
local api = import 'liar/api.libsonnet';
local orders = [
  { id: 1, total: 500, placed_at: '2024-02-01' },
  { id: 2, total: 900, placed_at: '2024-01-15' },
  { id: 3, total: 500, placed_at: '2024-03-10' },
];
local day(date) = std.parseInt(std.strReplace(date, '-', ''));

{
  byTotalDesc: [o.id for o in std.sort(orders, function(o) [-o.total, o.id])],
  byDateDesc: [o.id for o in std.sort(orders, function(o) [-day(o.placed_at), o.id])],
  sortByTotalDesc: [o.id for o in api.sortBy(orders, ['-total', 'id'])],
  sortByDateDesc: [o.id for o in api.sortBy(orders, '-placed_at')],
}
```

<!-- liar:run -->
```sh
$ liar eval sort.jsonnet
{
  "byDateDesc": [
    3,
    1,
    2
  ],
  "byTotalDesc": [
    2,
    1,
    3
  ],
  "sortByDateDesc": [
    3,
    1,
    2
  ],
  "sortByTotalDesc": [
    2,
    1,
    3
  ]
}
```

The rest, each with the first line of the error it produces:

| the habit | write instead | the error |
|---|---|---|
| `std.parseInt(s, 10)` | `std.parseInt(s)`, base 10 only | `function expected 1 positional argument(s), but got 2` |
| `std.find(',', s)` on a string | `std.findSubstr(',', s)`; `std.find` is for arrays | `find second parameter should be an array, got string` |
| `std.split(s, '')` for the characters | `std.stringChars(s)` | `std.split second parameter must have length 1 or greater, got 0` |
| a regex, `std.regexMatch` | there is none: test characters with `std.stringChars` and `std.member` | `Field does not exist: regexMatch` |
| `std.parseInt` to check "digits only" | the same: `std.parseInt('-3')` is `-3`, and `std.parseInt('1.5')` is an error, not `false` | `1.5 is not a base 10 integer` |
| `req.query.sort` for a field a request may leave out, as JavaScript's `undefined` | `std.get(req.query, 'sort')`, which is `null` when it is absent | `Field does not exist: sort` |
| a name from another language (`toNumber`, `asciiToLower`, `sortBy`) | what the `liar: hint:` line after the error names; `std.objectFieldsAll(std)` lists all this build has | `Field does not exist: …` |
| a keyword as a key, as JSON allows: `{ error: 'x' }` | the key in quotes, `{ 'error': 'x' }`; the same for `null`, `true`, `if` and Jsonnet's other keywords | `Unexpected: "error" while parsing field definition` |

When an error is a `std` member that does not exist, or a `std.native` name liar has no native
for, liar prints the error as it is and then one line naming the nearest names that do exist (at
a field another object does not have, the line names `std.get` instead, and at an `error` key
without quotes, the quotes):

<!-- liar:write lower.jsonnet -->
```jsonnet
{ name: std.asciiToLower('Alice') }
```

<!-- liar:run -->
```sh
$ liar eval lower.jsonnet
RUNTIME ERROR: Field does not exist: asciiToLower
	/home/you/mock/lower.jsonnet:1:9-25	object <anonymous>
	Field "name"	
	During manifestation	

liar: hint: std has no asciiToLower; nearest in std: asciiLower
```

`liar serve` prints the same line after the error on stderr, `liar routes` after a router that does
not load, and the MCP `routes` and `log` tools carry it as `hint`; the 500 a client gets is the
error alone.

A digits-only check, then, is the characters, not `std.parseInt`:

<!-- liar:write digits.jsonnet -->
```jsonnet
local digitsOnly(s) = s != '' && std.all([std.member('0123456789', c) for c in std.stringChars(s)]);

{ [s]: digitsOnly(s) for s in ['42', '', '-3', '1.5', '07'] }
```

<!-- liar:run -->
```sh
$ liar eval digits.jsonnet
{
  "": false,
  "-3": false,
  "07": true,
  "1.5": false,
  "42": true
}
```
