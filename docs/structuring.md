# Structuring a mock

One file is enough for a handful of routes. Past that, three things start to matter: keeping
fixtures out of the router, sharing what repeats between routes, and letting whoever *runs* the
mock choose what it answers without editing it. All three are ordinary Jsonnet, not liar
features.

<!-- liar:root /home/you/blog -->

## A small tree

```text
blog/
  liar.jsonnet
  data/
    posts.json
  lib/
    posts.jsonnet
```

`data/` holds fixtures, plain JSON or Jsonnet. `lib/` holds helpers a route imports. Neither
name is special to liar.

In a monorepo, a package's mock can live in `.liar/`, beside the package's other tooling
folders: [`liar serve`](reference/commands.md#liar-serve) says where liar looks for a mock.

## Sharing a helper

A list shows less of a post than its own page does. Write that entry once, and import it everywhere a
route lists posts:

<!-- liar:write lib/posts.jsonnet -->
```jsonnet
{
  // What a list shows of a post: enough to pick one, and where to get the rest.
  summary(post):: { id: post.id, title: post.title, url: '/posts/' + post.id },
}
```

<!-- liar:write data/posts.json -->
```json
[
  { "id": 1, "title": "Hello, world", "status": "published" },
  { "id": 2, "title": "Notes on mocks", "status": "draft" }
]
```

<!-- liar:write liar.jsonnet -->
```jsonnet
local posts = import 'data/posts.json';
local errors = import 'liar/errors.libsonnet';
local lib = import 'lib/posts.jsonnet';

{
  '/posts': { GET: { body: std.map(lib.summary, posts) } },
  '/posts/{id}': {
    GET(req):
      local found = std.filter(function(p) std.toString(p.id) == req.path.id, posts);
      if found == [] then errors.notFound404(req.path.id) else { body: found[0] },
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
$ curl -s localhost:8080/posts
[{"id":1,"title":"Hello, world","url":"/posts/1"},{"id":2,"title":"Notes on mocks","url":"/posts/2"}]
```

The 404 is not written here: `liar/errors.libsonnet` is built in and has a function for each status,
so a shape every API shares does not need a file of its own. `lib/` is for what only this mock
has.

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' localhost:8080/posts/9
{"detail":"not found","id":"9","status":404,"title":"Not Found","type":"about:blank"}
status 404
```

<!-- liar:stop -->

A second route that lists posts, a search say, calls the same `lib.summary`. Change the entry
once, and every route that uses it changes together.

## One route file per resource

A router does not have to be one object written out in one place. It has to *evaluate* to one
object, and Jsonnet's `+` merges objects, so a router can be the sum of several files, each
scoped to one resource:

<!-- liar:write routes/posts.jsonnet -->
```jsonnet
local posts = import '../data/posts.json';
local errors = import 'liar/errors.libsonnet';
local lib = import '../lib/posts.jsonnet';

{
  '/posts': { GET: { body: std.map(lib.summary, posts) } },
  '/posts/{id}': {
    GET(req):
      local found = std.filter(function(p) std.toString(p.id) == req.path.id, posts);
      if found == [] then errors.notFound404(req.path.id) else { body: found[0] },
  },
}
```

<!-- liar:write routes/health.jsonnet -->
```jsonnet
{ '/health': { GET: { body: { ok: true } } } }
```

<!-- liar:write liar.jsonnet -->
```jsonnet
(import 'routes/posts.jsonnet') + (import 'routes/health.jsonnet')
```

<!-- liar:run -->
```sh
$ liar routes
GET  /posts/{id}
GET  /health
GET  /posts
```

`liar.jsonnet` still evaluates to one object, built from two imports. Past a handful of
resources, this is the layout to use: one file per resource, and `liar.jsonnet` the list of what
to add together.

## Scenarios: letting a caller choose the answer

A route that always answers the same way cannot stand in for an empty list, a slow backend, or
an error the real API sometimes returns. There are two ways to let the caller choose, without
editing the router:

**A flag at startup**, read with `std.extVar`, for a whole test run that wants one scenario for
its duration:

<!-- liar:write scenario-extvar.jsonnet -->
```jsonnet
{
  '/orders': {
    GET(req):
      if std.extVar('scenario') == 'empty' then { body: [] }
      else { body: [{ id: 1, total: 42 }] },
  },
}
```

<!-- liar:run -->
```sh
$ liar routes --var scenario=empty scenario-extvar.jsonnet
GET  /orders
```

`--var scenario=empty` sets what `std.extVar('scenario')` reads. `liar serve` takes the same flag.

**A header or query parameter**, read from the request, for a suite that wants a different
scenario per test without restarting the server:

<!-- liar:write scenario-header/liar.jsonnet -->
```jsonnet
{
  '/orders': {
    GET(req):
      local scenario = std.get(req.headers, 'X-Mock-Scenario', 'default');
      if scenario == 'empty' then { body: [] }
      else if scenario == 'error' then { status: 500, body: { 'error': 'upstream unavailable' } }
      else { body: [{ id: 1, total: 42 }] },
  },
}
```

<!-- liar:serve -->
```sh
$ liar serve scenario-header/liar.jsonnet
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s -H 'X-Mock-Scenario: empty' localhost:8080/orders
[]
$ curl -s -w '\nstatus %{http_code}\n' -H 'X-Mock-Scenario: error' localhost:8080/orders
{"error":"upstream unavailable"}
status 500
```

<!-- liar:stop -->

## The framework: a folder for each kind of file

Past a few resources, a mock is easier to find your way around when each kind of file has a
folder of its own. `liar import` writes this layout from an OpenAPI spec, and a mock written by
hand can follow it too. It is a convention of plain files: `liar serve` does not depend on it.

| folder | holds |
|---|---|
| `routes/` | what each operation answers, one file per resource or tag |
| `data/` | the records, one JSON array per model |
| `model/` | what a record looks like, with a value for every field a record leaves out |
| `schema/` | each model as JSON Schema, which a request body is checked against |
| `lib/` | helpers that only this mock has |
| `tests/` | requests and the status each must get, which `liar test` runs |

`liar.jsonnet` adds the route files together, as above. [The framework's
layout](reference/framework.md) has every file an import writes.

## Where to go next

- [The built-ins reference](reference/builtins.md): `api.list`, `api.one`, `errors.*` and the
  rest.
- [Validating requests](guides/validation.md): judging what a client sent.
- [Test data](guides/test-data.md): fixtures too large to write by hand.
