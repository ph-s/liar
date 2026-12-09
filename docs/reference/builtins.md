# Reference: the built-ins

Twelve libraries ship in the binary. A route imports one by its name,
`import 'liar/api.libsonnet'`. You add no file of your own.

<!-- liar:root /home/you/probe -->

| library | for |
|---|---|
| [`api`](#liarapilibsonnet) | a list and a lookup in one call each, paging, filtering and sorting, and the four writes over a stored collection |
| [`store`](#liarstorelibsonnet) | reading the data clients have written, where the `api` helpers do not fit |
| [`errors`](#liarerrorslibsonnet) | an answer for each HTTP status, errors as Problem Details |
| [`http`](#liarhttplibsonnet) | answering as an operation declares, and failing a request a test should not send |
| [`rand`](#liarrandlibsonnet) | values drawn from a seed, the same on every run |
| [`schema`](#liarschemalibsonnet) | checking a value against a JSON Schema |
| [`time`](#liartimelibsonnet) | instants, durations and the mock's clock |
| [`uuid`](#liaruuidlibsonnet) | UUIDs that are the same on every run |
| [`crypto`](#liarcryptolibsonnet) | message authentication, for a webhook's signature |
| [`jwt`](#liarjwtlibsonnet) | issuing and checking a JSON Web Token |
| [`url`](#liarurllibsonnet) | building and reading URLs, for a link, a cursor or a redirect |
| [`jsonpatch`](#liarjsonpatchlibsonnet) | applying a JSON Patch a client sends |

## `liar/api.libsonnet`

A list and a lookup in one call each, and the four writes. They serve a **document**,
`{ rows, key }`: rows you have, or a stored collection from `api.stored`.

```jsonnet
local api = import 'liar/api.libsonnet';
```

| member | serves |
|---|---|
| `api.list(doc, filterParam=null)` | every row as a page, `{ total, limit, offset, items }`, by `?limit=` (20) and `?offset=` (0). `filterParam` names a field `?<field>=` filters by |
| `api.one(doc, param='id')` | the row whose key is the path parameter `param`, or a `404` |
| `api.stored(name, key='id')` | a document of the written collection `name`, for `list`, `one` and the writes |
| `api.index(rows, key)` | `rows` as an object by `key`: the shape of a collection in `store::` |
| `api.create(doc)`, `api.replace(doc)`, `api.patch(doc)`, `api.remove(doc)` | `POST`, `PUT`, `PATCH` and `DELETE` over a stored document; join them with `+` |
| `api.page(rows, req, by={})`, `api.filter(rows, req, params)`, `api.sort(rows, req, by)` | paging, filtering and sorting for a list you build yourself |
| `api.sortBy(rows, by)` | `rows` sorted by several fields, `'-'` before a name for descending |
| `api.link(req, query)`, `api.linkHeader(req, page)` | the request's URL with other query parameters, and a `Link` header for a page |

<!-- liar:write api-demo/liar.jsonnet -->
```jsonnet
local api = import 'liar/api.libsonnet';

local users = [{ id: 1, name: 'Alice' }, { id: 2, name: 'Bob' }];
local usersDoc = { rows: users, key: 'id' };

{
  '/users': api.list(usersDoc),
  '/users/{id}': api.one(usersDoc),
}
```

<!-- liar:serve -->
```sh
$ liar serve api-demo/liar.jsonnet
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/users
{"items":[{"id":1,"name":"Alice"},{"id":2,"name":"Bob"}],"limit":20,"offset":0,"total":2}
$ curl -s -w '\nstatus %{http_code}\n' localhost:8080/users/9
{"detail":"not found","id":"9","status":404,"title":"Not Found","type":"about:blank"}
status 404
```

<!-- liar:stop -->

### What the four writes answer

| helper | method | answers |
|---|---|---|
| `create` | `POST` | `201` with the record; the key is the body's own, or the next free integer; `409` when that record exists |
| `replace` | `PUT` | `200` with the new record, `404` when there is none |
| `patch` | `PATCH` | `200`, the body merged in, so `null` removes a field; `404` when there is none |
| `remove` | `DELETE` | `204`, or `404` when there is none |

### Paging, filtering and sorting

`api.list` pages by offset. For another style, build the list yourself: `api.filter` keeps the
rows that match the query parameters you name, `api.sort` orders them by a parameter such as
`?sort=-age`, and `api.page` cuts a page by offset, page number, cursor or token. A page's
`invalid` is the `400` to answer when a number in the query does not read.

## `liar/store.libsonnet`

The data clients have written. A route that the `api` helpers do not cover reads it here.
[Remembering what a client writes](../guides/writes.md) is the guide.

```jsonnet
local store = import 'liar/store.libsonnet';
```

| member | returns |
|---|---|
| `store.get(name, key)` | one record of the collection `name`, or `null` |
| `store.rows(name)` | every record of the collection, in key order |
| `store.nextId(name)` | the next free integer key; a deleted id is not used again |
| `store.resetTo(current, initial)` | the `store` that puts every collection back to `initial`: `store.resetTo(req.store, $.store)` |

## `liar/errors.libsonnet`

One helper for each HTTP status, named for it: `notFound404`, `conflict409`,
`tooManyRequests429`. A 4xx or 5xx helper answers Problem Details (RFC 9457). Its `message` is
the answer's `detail`.

```jsonnet
local errors = import 'liar/errors.libsonnet';
```

| member | answers |
|---|---|
| `errors.badRequest400(message, extra={})` | `400`; `extra` adds members to the body |
| `errors.notFound404(id)` | `404`, naming the `id` |
| `errors.unprocessableContent422(message)` | `422` |
| `errors.tooManyRequests429(message, retryAfter=null)` | `429`, with `Retry-After` if set |
| `errors.created201(body, location=null)` | `201`, with `Location` if set |
| `errors.noContent204()` | `204`, with no body |
| `errors.found302(location)` | a redirect |
| `errors.response(status, message, extra={})` | Problem Details at any status |

The other statuses follow the same pattern. `liar docs builtins` lists them all.

## `liar/http.libsonnet`

```jsonnet
local http = import 'liar/http.libsonnet';
```

| member | returns |
|---|---|
| `http.answer(req, op, response)` | `response`, or the status the request asks for with `Prefer: code=NNN`, or the refusal for a parameter or a body that breaks the operation's schema. A mock `liar import` wrote answers this way |
| `http.empty(status)` | a response with no body |
| `http.reject(message)` | fails the request: liar answers `500` marked `rejected`, for a component test's double ([validating requests](../guides/validation.md#the-components-mistake-in-a-test-httpreject)) |

### Rejecting a request: `http.reject`

Write it as the message of an `assert`, which is read only when the check fails:
`assert violations == [] : http.reject('body: ' + std.join('; ', violations));`.

## `liar/rand.libsonnet`

Values drawn from a seed you give: the same seed draws the same value on every run.
[Writing test data](../guides/test-data.md) is the guide.

```jsonnet
local rand = import 'liar/rand.libsonnet';
```

| member | returns |
|---|---|
| `rand.int(seed, n)` | an integer from `0` to `n - 1` |
| `rand.between(seed, lo, hi)` | an integer from `lo` to `hi` |
| `rand.pick(seed, list)` | one element of `list` |
| `rand.derive(seed, salt)` | another seed, so two fields drawn from one seed do not move together |

## `liar/schema.libsonnet`

`schema.validate(schema, value)` checks a value against a JSON Schema and returns every
violation as a string, or `[]`. It never fetches a remote `$ref`.
[Validating requests](../guides/validation.md) is the guide.

## `liar/time.libsonnet`

```jsonnet
local time = import 'liar/time.libsonnet';
```

| member | returns |
|---|---|
| `time.now()` | the instant the mock's clock reads |
| `time.add(t, duration)` | `t` moved by a duration such as `'1h30m'` or `'-24h'` |
| `time.diff(a, b)` | `a - b` in seconds |
| `time.parse(s)`, `time.format(t)` | an instant read from text, and written as text, in RFC 3339 unless a layout is given |
| `time.unix(t)`, `time.fromUnix(seconds)` | seconds since 1970, as a JWT's `exp` holds them, and back |

## The mock's clock

`time.now()` does not read the machine's clock unless you ask, so a route that reads it answers
the same on every run. `--clock` sets it:

| `--clock` | the clock reads | the same requests get the same bytes |
|---|---|---|
| not given | `2025-04-01T12:34:56Z` | on every run and machine |
| an RFC 3339 instant, `--clock 2030-06-01T12:00:00Z` | that instant | on every run and machine |
| `--clock start` | the moment liar started, in whole seconds | within one run; another run differs |
| `--clock real` | the machine's clock, on every call | no |

## `liar/uuid.libsonnet`

| member | returns |
|---|---|
| `uuid.v4(seed)` | a UUID derived from `seed`, the same on every run |
| `uuid.v5(namespace, name)` | the version-5 UUID of `name` |

## `liar/crypto.libsonnet`

| member | returns |
|---|---|
| `crypto.hmac(alg, key, message)` | the HMAC of `message`, as `{ hex, base64, base64url }`, for a webhook's signature |

## `liar/jwt.libsonnet`

| member | returns |
|---|---|
| `jwt.sign(claims, key, alg)` | a signed token |
| `jwt.verify(token, key, algs)` | `{ ok: true, claims }` when the signature holds and the token has not expired by the mock's clock, or `{ ok: false, reason }` |
| `jwt.decode(token)` | the token's header and claims, unchecked |

## `liar/url.libsonnet`

| member | returns |
|---|---|
| `url.parse(s)`, `url.build(parts)` | a URL as its parts, and back |
| `url.encode(s)`, `url.decode(s)` | text escaped for a path segment or a query value, and back |
| `url.isHttp(s)` | whether `s` is an absolute `http` or `https` URL, as `send` needs |

## `liar/jsonpatch.libsonnet`

| member | returns |
|---|---|
| `jsonpatch.apply(doc, patch)` | `doc` with a JSON Patch (RFC 6902) applied, or an error |
| `jsonpatch.attempt(doc, patch)` | `{ doc, error }`, for a route that answers a patch that does not apply with a `4xx` |

## Changing a built-in

Copy the library into your project and import the copy. `liar export libs` writes the libraries
this binary serves into `.liar/lib/liar/`, which is the source to copy
([`liar export`](commands.md#liar-export)).
