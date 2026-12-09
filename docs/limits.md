# Current limits

What liar does not do today. Each limit says what to do instead.

<!-- liar:root /home/you/shop -->

## Written data is in memory, and one level deep

A route can write ([writes](guides/writes.md)), and the next read sees it, but nothing is saved:
the next start begins from the liar file's `store::`. `GET /_liar/store` answers the data, and
saved to a file it is what [`liar eval --store`](reference/commands.md#liar-eval) reads. `liar
serve` cannot start from such a file, so data does not carry over between sessions.

Collections are one level deep: `collection → key → record`. A nested resource is a collection of
its own with a field that points back, and a write that spans two collections is one `store` with
both in it. A record is any JSON value but `null`, since a `null` record is how a write deletes its
key.

A route that reads a whole collection (`req.store.tasks`) pays to convert it on every request.
`api.list`, `api.one` and the write helpers avoid that for a lookup by key. A filtered, paged list
of ten thousand stored records still takes several times what it takes over a static document:
about 32 ms against 5 ms on this repository's benchmark.

## No binary request bodies

A Jsonnet string is Unicode text, so a request body has to be one too. A form-encoded or text body
reaches `req.body` as one string, and a body that is not valid UTF-8 is a `400`, not a route
decision:

<!-- liar:write liar.jsonnet -->
```jsonnet
{ '/upload': { POST(req): { body: { ok: true } } } }
```

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ printf '\xff\xfe\x00\x01' | curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/octet-stream' --data-binary @- localhost:8080/upload
{"detail":"request body is not valid UTF-8; a Jsonnet string is Unicode text, so binary bodies cannot be represented","status":400,"title":"Bad Request","type":"about:blank"}
status 400
```

An endpoint that receives binary, such as an image upload, cannot be mocked with a request body
today. A route can still *serve* binary-looking bytes as a response body. A route that only
forwards, `{ proxy: URL }` written as a value, never reads the body, so binary passes through it
([forwarding a request](reference/router.md#forwarding-a-request-proxy)).

## A 1 MiB request body cap

A bigger body is a `413`, whatever the `Content-Type`, except through a `{ proxy: URL }` written
as a value, which sends the body on unread:

<!-- liar:run -->
```sh
$ head -c 1100000 /dev/zero | tr '\0' 'a' | curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: text/plain' --data-binary @- localhost:8080/upload
{"detail":"request body exceeds the 1048576-byte limit","status":413,"title":"Content Too Large","type":"about:blank"}
status 413
```

<!-- liar:stop -->

## A path parameter is always a string

`/posts/{id}` gives a route `req.path.id` as `"7"`, never `7`: there is no way to declare a
parameter as a number. Compare it as a string, or parse it, in the route:
[the tutorial hits this directly](tutorial.md#1-serve-a-fixture-from-a-file).

## `liar import` makes about a third of a spec's resources stateful

Over the 35 public specs liar's corpus check imports, about a third of the CRUD-looking resources
become stateful. The rest are served stateless, from the spec's examples, and the import's report
gives the reason for each ([which resources become stateful](reference/import.md#which-resources-become-stateful)).
A stateful create fills in the fields its body leaves out below the top level with the schema's
`const`, `default` or example, or a seeded draw, and the report names them as fields the mock does
not compute. The spec's own logic, a new order that is `pending` or a total that is a sum, is not
in its schemas: write it in the create's `compute` step
([logic of your own](guides/openapi.md#logic-of-your-own)). A write to a stateless resource answers
its body over the model and stores nothing; to keep it, give its route a `store`
([remembering what a client writes](guides/writes.md)).

## `liar import` leaves out what the router cannot match

A few things in a spec are not imported, and the import names each on stderr:

- A path liar's router cannot match, such as `/files/{name}.json`, where a parameter shares a
  segment with text, is left out. Have your agent write a route for it, or write one by hand.
- Of two paths that differ only in their parameters' names, such as `/deployments/{id}` and
  `/deployments/{idOrUrl}`, the one with more operations is served and the other is left out:
  the router matches a parameter by its place, not its name. Add the other path's operations to
  the route that is served.
- A `$ref` to another file or a URL is refused: liar reads the one spec you name, and fetches
  nothing it points to. Bundle the spec into one file first.
- A Swagger 2 spec is not read. Convert it to OpenAPI 3 first.

## `liar import` does not merge a new version of a spec into your edits

`liar import --overwrite` replaces the files it writes, your edits to them included, and leaves a
file that the new version dropped. To keep your edits, apply the difference between an import of
the old version and one of the new with `diff` and GNU `patch`, and resolve the conflicts. Your
agent can do these steps ([import again](guides/openapi.md#import-again)).

## No generated datasets

A record in `data/` is written by your agent, by hand, or by a tool outside liar: neither
`liar import` nor the [framework](reference/framework.md) generates a dataset. A few hundred rows
can be drawn from a seed in Jsonnet instead
([seeded rows](guides/test-data.md#seeded-once-there-are-more-rows-than-are-worth-typing)).
