# Reference: the built-in libraries

Every member of each library `import 'liar/<name>.libsonnet'` reads from the binary, with its
parameters. The members are hidden fields, so `std.objectFields` answers `[]` for a library;
`std.objectFieldsAll` lists them:

<!-- liar:root /home/you/mock -->

<!-- liar:write members.jsonnet -->
```jsonnet
local store = import 'liar/store.libsonnet';
{ fields: std.objectFields(store), all: std.objectFieldsAll(store) }
```

<!-- liar:run -->
```sh
$ liar eval members.jsonnet
{
  "all": [
    "get",
    "nextId",
    "resetTo",
    "rows"
  ],
  "fields": []
}
```

`liar docs router` shows most of them at work in a route.

## `liar/store.libsonnet`

The data clients have written, read in a route by the collection's name. `req.store` is the
same data as a plain object; these do not take it.

- `get(name, key)`: the record `key` names in the collection `name`, or `null`.
- `rows(name)`: every record, in key order.
- `nextId(name)`: one more than the largest integer key, or `1`; it never mints an id a delete
  freed.
- `resetTo(current, initial)`: the store write that puts every collection back to `initial`.

## `liar/api.libsonnet`

A route from a document `{ rows, key }`, or from `stored(…)`: each answers `{ GET(req): … }` or the
like, and they compose with `+`.

- `list(doc, filterParam=null)`: every row as `{ total, limit, offset, items }`, paged by `?limit=`
  (20) and `?offset=` (0), and filtered by `?<filterParam>=` if set.
- `one(doc, param='id')`: the row the path parameter `param` names, or a `404`.
- `stored(name, key='id', transform=null)`: a document over the store's collection `name`.
- `create(doc)`, `replace(doc, param='id')`, `patch(doc, param='id')`, `remove(doc,
  param='id')`: `POST`, `PUT`, `PATCH` and `DELETE` on a stored document.
- `page(rows, req, by={})`: a page of rows as `{ items, total, hasMore, size, offset, page, next,
  prev, nextToken, prevToken, invalid }`. `by` names the parameters: `style` is `offset` (`size`,
  `offset`), `page` (`page`, `base`, `size`), `cursor` (`after`, `before`, `key`, `size`), `token`
  (`token`, `size`) or `none`; `default` is the size when none is sent (20; `null` for every
  row). Left out, `by` is `?limit=` and `?offset=`. `invalid` is the `400` for a number that
  does not read, else `null`; the page reads it as unsent.
- `filter(rows, req, params)`: the rows that match every parameter sent: a name, `{ name,
  explode: true }` or `{ name, delimiter }`, or an array of them. A value matches the field as
  its string, number or boolean, or an item of a list field.
- `sort(rows, req, by)`: rows in the order `?<by.param>=` asks, a field name ascending or `-`
  and one descending, else `by.default`, ties by `by.key`; unchanged when a row lacks the field.
- `sortBy(rows, by)`: rows sorted by a key or a list of keys: a field name, `-` before one for
  descending, a function of a row, or `{ key, desc }`; stable.
- `link(req, query)`: the request's URL with `query` set, or `null` for `null`: `link(req,
  p.next)`.
- `linkHeader(req, page)`: a `Link` header of the page's `next` and `prev`.
- `index(rows, key)`: an object of rows by `key`, which is what `store::` holds; the first of
  two rows with one key is kept, and a row with no key is left out.

## `liar/errors.libsonnet`

An envelope for each status. A 4xx or 5xx is Problem Details (RFC 9457): `{ type, title, status,
detail, …extra }` as `application/problem+json`.

- `response(status, message, extra={})`: any status, `message` as the `detail`; `extra` is merged last
  and may set `type`, `title` or `instance`, but not a `status` other than the HTTP status.
- 2xx and 3xx, each `(body)` unless named: `ok200`, `created201(body, location=null)`,
  `accepted202(body=null)`, `nonAuthoritativeInformation203`, `noContent204()`,
  `resetContent205()`, `partialContent206`, `multiStatus207`, `alreadyReported208`, `imUsed226`,
  `multipleChoices300(body, location=null)`, and `(location, body=null)` for `movedPermanently301`,
  `found302`, `seeOther303`, `useProxy305`, `temporaryRedirect307`, `permanentRedirect308`;
  `notModified304()`.
- 4xx and 5xx, each `(message=<a default>, extra={})` unless named: `badRequest400(message,
  extra={})`, `unauthorized401`, `paymentRequired402`, `forbidden403`, `notFound404(id,
  extra={})`, `methodNotAllowed405(message, extra={}, allow=null)`, `notAcceptable406`,
  `proxyAuthenticationRequired407`, `requestTimeout408`, `conflict409`, `gone410`,
  `lengthRequired411`, `preconditionFailed412`, `contentTooLarge413`, `uriTooLong414`,
  `unsupportedMediaType415`, `rangeNotSatisfiable416`, `expectationFailed417`, `imATeapot418`,
  `misdirectedRequest421`, `unprocessableContent422`, `locked423`, `failedDependency424`,
  `tooEarly425`, `upgradeRequired426`, `preconditionRequired428`, `tooManyRequests429(message,
  extra={}, retryAfter=null)`, `requestHeaderFieldsTooLarge431`, `unavailableForLegalReasons451`,
  `internalServerError500`, `notImplemented501`, `badGateway502`, `serviceUnavailable503(message,
  extra={}, retryAfter=null)`, `gatewayTimeout504`, `httpVersionNotSupported505`,
  `variantAlsoNegotiates506`, `insufficientStorage507`, `loopDetected508`, `notExtended510`,
  `networkAuthenticationRequired511`.

## `liar/rand.libsonnet`

Values drawn from an explicit `seed`, a number: the same seed draws the same value on every run.

- `int(seed, n)`: an integer in `[0, n)`.
- `derive(seed, salt)`: an independent sub-seed, for a second field drawn from one seed.
- `pick(seed, list)`: one element of `list`.
- `between(seed, lo, hi)`: an integer in `[lo, hi]`, both ends included.

## `liar/http.libsonnet`

- `answer(req, op, response)`: `response`, or the declared response a `Prefer: code=NNN` header
  asks for, or the one for a parameter or a body that breaks its schema; then `response`, and any
  `store` or `send` in it, is never read. `op` is `{ responses, params, requestBody,
  showViolations }`, each optional; the docs' built-ins reference has every field. A mock
  `liar import` writes answers every operation with it.
- `empty(status, headers={})`: a response with no body.
- `reject(message)`: raises `message` and marks the request rejected: a `500` marked `rejected`, not
  `config-error`, for a request the client got wrong. Write it as an assert's message:
  `assert cond : http.reject('what is wrong');`.

## `liar/schema.libsonnet`

- `validate(schema, instance)`: every violation of `instance` against the JSON Schema `schema`,
  as a list of strings; `[]` when it holds. Offline: a remote `$ref` is an error.

## `liar/time.libsonnet`

An instant is an RFC 3339 string in UTC; a duration is Go's (`'1h30m'`, `'-24h'`) or a number of
seconds. The clock is the mock's, `--clock`.

- `now()`: the mock's current instant.
- `parse(s, layout=null)`, `format(t, layout=null)`: between an instant and a string in `layout`:
  `null` for RFC 3339, `'http'` for an HTTP date, or a Go layout.
- `add(t, duration)`: `t` moved by `duration`, which may be negative.
- `diff(a, b)`: `a - b` in seconds.
- `epoch`: `'1970-01-01T00:00:00Z'`.
- `unix(t)`, `fromUnix(seconds)`: between an instant and Unix seconds.

## `liar/uuid.libsonnet`

- `v4(seed)`: a version-4-shaped UUID derived from `seed`, a number or a string.
- `v5(namespace, name)`: the RFC 9562 version-5 UUID of `name` in `namespace`.
- `namespace`: `dns`, `url`, `oid` and `x500`, the standard namespaces for `v5`.

## `liar/crypto.libsonnet`

- `hmac(alg, key, message)`: the HMAC of `message` under `key`, `alg` one of `'sha256'`, `'sha384'`
  and `'sha512'`, as `{ hex, base64, base64url }`. For a mock: a signature compared with `==` is
  not compared in constant time.

## `liar/jwt.libsonnet`

- `sign(claims, key, alg, header={})`: a compact token of `claims`, signed with `key`.
- `decode(token)`: `{ ok: true, header, claims }` without checking the signature, or
  `{ ok: false, reason }`.
- `verify(token, key, algs)`: `{ ok: true, header, claims }` when it is signed with `key` under one
  of `algs` and valid by the mock's clock, else `{ ok: false, reason }`. It checks no `aud` and no
  `iss`, so a route checks them. For a mock, not to protect anything real.

## `liar/url.libsonnet`

- `parse(s)`: `{ scheme, host, port, path, query, fragment }`, `query` as `{ name: [values] }`.
- `build(parts)`: the URL of `parts`, any of `parse`'s fields, escaped.
- `encode(s)`, `decode(s)`: `%XX` escaping of every byte but letters, digits and `-._~`, and back.
- `isHttp(s)`: whether `s` is an absolute `http` or `https` URL, the URL a `send` takes; check a
  URL the request names before sending to it, since a `send` it refuses is the route's `500`.

## `liar/jsonpatch.libsonnet`

- `apply(doc, patch)`: `doc` with an RFC 6902 patch applied, or an error naming the operation.
- `attempt(doc, patch)`: `{ doc, error }`, the patched `doc` and a `null` error, or a `null` doc
  and why the patch does not apply.
