# Tutorial: a mock blog API

You will build a small mock API for a blog: a fixture, a lookup with its `404`, then the
built-ins that do both, and a write the next read sees. It starts where
[Getting started](getting-started.md) and [The request and the answer](request-and-answer.md)
end. You need `liar`, `curl` and a text editor.

<!-- liar:root /home/you/blog -->

Make an empty directory and work inside it:

```sh
mkdir blog
cd blog
```

Leave `liar serve` running in its own terminal, and use a second one for `curl`.

## 1. Serve a fixture from a file

JSON is valid Jsonnet, so a fixture can live in its own JSON file. Create `posts.json`:

<!-- liar:write posts.json -->
```json
[
  { "id": 1, "title": "Hello, world", "status": "published" },
  { "id": 2, "title": "Notes on mocks", "status": "draft" }
]
```

and `liar.jsonnet`, which reads it:

<!-- liar:write liar.jsonnet -->
```jsonnet
local posts = import 'posts.json';

{
  '/posts': {
    GET: { status: 200, body: posts },
  },
  '/posts/{id}': {
    GET(req):
      local found = std.filter(function(p) std.toString(p.id) == req.path.id, posts);
      { status: 200, body: found[0] },
  },
}
```

`local posts = import 'posts.json'` names the file's contents. `std.filter` keeps the post whose
id is the one in the URL.

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/posts/2
{"id":2,"status":"draft","title":"Notes on mocks"}
```

Now ask for a post that does not exist:

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' localhost:8080/posts/9
RUNTIME ERROR: Index 0 out of bounds, not within [0, 0)
	/home/you/blog/liar.jsonnet:10:28-36	object <anonymous>
	Field "body"	
	Field "result"	
	During manifestation	

status 500
```

That is Jsonnet's own error, with the file, line and columns. The server is still running.
Your route asked for the first post of an empty list.

## 2. Answer 404

Make a missing post a proper 404 with an error body:

<!-- liar:write liar.jsonnet -->
```jsonnet
local posts = import 'posts.json';

{
  '/posts': {
    GET: { status: 200, body: posts },
  },
  '/posts/{id}': {
    GET(req):
      local found = std.filter(function(p) std.toString(p.id) == req.path.id, posts);
      if std.length(found) == 0
      then { status: 404, body: { 'error': 'no such post' } }
      else { status: 200, body: found[0] },
  },
}
```

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' localhost:8080/posts/9
{"error":"no such post"}
status 404
```

The key `'error'` is in quotes because `error` is a Jsonnet keyword.

That is a complete mock: a router, a fixture and an error path. The next step replaces both
routes with two lines.

<!-- liar:stop -->

## 3. Let the built-ins do it

Every resource needs a list, a lookup by id, and a 404. `liar/api.libsonnet` ships in the binary
and does all three. Give it your rows and the field that identifies one. One thing changes for a
client: `api.list` answers a page of rows, not a bare list, so `GET /posts` gets an object with
the rows in `items`.

<!-- liar:write liar.jsonnet -->
```jsonnet
local posts = import 'posts.json';
local api = import 'liar/api.libsonnet';

local postsDoc = { rows: posts, key: 'id' };

{
  '/posts': api.list(postsDoc),
  '/posts/{id}': api.one(postsDoc),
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
{"items":[{"id":1,"status":"published","title":"Hello, world"},{"id":2,"status":"draft","title":"Notes on mocks"}],"limit":20,"offset":0,"total":2}
$ curl -s -w '\nstatus %{http_code}\n' localhost:8080/posts/9
{"detail":"not found","id":"9","status":404,"title":"Not Found","type":"about:blank"}
status 404
```

<!-- liar:stop -->

`/posts` now answers a page, `{ items, limit, offset, total }`, which `?limit=` and `?offset=`
move through. The 404's body is Problem Details (RFC 9457), the standard shape of an HTTP error,
which every error of the built-ins and of liar itself takes. If your API answers a bare list, keep
step 2's `GET /posts` and use `api.one` for the rest. [The built-ins
reference](reference/builtins.md) has the rest.

## 4. Remember a write

A mock that accepts `POST /posts` and then lists the same posts as before makes correct client
code look broken. Make the posts a collection the mock remembers:

<!-- liar:write liar.jsonnet -->
```jsonnet
local api = import 'liar/api.libsonnet';

local posts = api.stored('posts');

{
  store:: { posts: api.index(import 'posts.json', 'id') },

  '/posts': api.list(posts) + api.create(posts),
  '/posts/{id}': api.one(posts),
}
```

`api.stored('posts')` names a collection, and `store::` is what it holds at the start:
`api.index` turns the rows of `posts.json` into an object of posts by `id`. The two colons make
`store` a hidden field, so it is not a route. `api.create` answers `POST`.

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"title":"Writes, remembered"}' localhost:8080/posts
{"id":3,"title":"Writes, remembered"}
status 201
$ curl -s localhost:8080/posts
{"items":[{"id":1,"status":"published","title":"Hello, world"},{"id":2,"status":"draft","title":"Notes on mocks"},{"id":3,"title":"Writes, remembered"}],"limit":20,"offset":0,"total":3}
$ curl -s localhost:8080/posts/3
{"id":3,"title":"Writes, remembered"}
```

<!-- liar:stop -->

Writes live in memory: a restart puts the posts back to `posts.json`.
[Remembering what a client writes](guides/writes.md) has `PUT`, `PATCH` and `DELETE`.

## Where next

- [Structuring a mock](structuring.md): several files, shared fixtures and scenarios.
- The guides do one job each: [Remembering what a client writes](guides/writes.md) is the next
  step from here.
