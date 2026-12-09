# Reference: the import's rules

What a mock that `liar import` wrote answers, which resources keep what a client writes, and the
report the import prints. The command and its flags are [`liar import`](commands.md#liar-import),
and the files it writes are [the framework's layout](framework.md#the-layout).

## What import reads from a spec

- **The base path.** Every path is served under the path of the spec's first `servers` entry: a
  server `https://api.example.com/v3` serves `/pets` at `/v3/pets`.
- **Responses.** Each is served with the status, headers and media type the spec declares. A
  value the spec gives no example is drawn to fit its schema, from a fixed seed, so it is the same
  on every run.
- **Lists and lookups.** A `GET` that answers a list of a model answers the records in `data/`. A
  `GET` that answers one model answers the record its path parameter names (`{petId}` is a
  `Pet`'s `id`), or the spec's `404`.
- **Filters and sorting.** A query parameter named like a field filters a list, unless its enum
  lists no value that the field holds. An enum of only `asc` and `desc` is a direction, not a
  filter. A parameter named `sort`, whose values are fields, orders it, `-` first for descending.
- **Checks.** A request whose parameters or body break the spec's schema gets the spec's `400` or
  `422`, and the violations go to the log.
- **Any declared status.** A request with `Prefer: code=404` gets the spec's `404` for that
  operation.

A spec's `$ref` to another file, Swagger 2, XML and multipart bodies are not read
([current limits](../limits.md#liar-import-leaves-out-what-the-router-cannot-match)).

## Callbacks and webhooks

An operation's `callbacks` are sent after its success, with the envelope's
[`send`](router.md#calling-back-send), to the URL the spec's expression reads, such as a
`callbackUrl` in the request body. A webhook of the spec becomes a function in
`lib/webhooks.libsonnet` that returns the request to send; the route that should fire it calls
it.

## Which resources become stateful

A spec does not say which operation creates what, so `liar import` reads it from the paths. A
collection and an item path below it (`/pets` and `/pets/{petId}`) become a **stateful
resource** when the spec has a `GET` of the list, a `GET` of one record by its key, and an
operation that writes it. A stateful resource keeps what clients write, in memory, starting from
`data/`: a `POST` creates, a `PUT` replaces, a `PATCH` merges, and a `DELETE` removes. Anything
less stays **stateless**: each operation answers as the spec describes, and nothing is kept.

Where the import cannot tell, say so in the spec:

- `x-liar-resource: false` on a path keeps it stateless;
- `x-liar-resource: <name>` on a path makes it a resource, stored under that name;
- `x-liar-key: <field>` names the field an item path's parameter matches;
- `liar import --stateless` makes nothing stateful.

Where an operation requires a security scheme, `lib/authorize.libsonnet` holds a function for it
that lets every request through until you write what it checks.

**The marks.** A `// TODO(liar):` comment marks each place left for you: a field a create should
compute, a status a rule in the spec's prose decides, a parameter nothing reads yet.
`grep -rn 'TODO(liar)' .` lists them all.

## liar's own errors in your shape

liar answers some requests itself, before any route, such as liar's `404` for a path the spec
does not have ([the markers](router.md#errors-and-the-liar-marker)). When the spec's errors share
one schema, such as `Error`, `liar import` writes [`onError::`](router.md#your-apis-error-shape-onerror)
so these answers take that shape too, with liar's message in its `message` field, and says so:

```text
liar import: liar's own 400, 404, 405 and 413 answer as Error, with liar's message in message
```

## The report

After the files it wrote, `liar import` prints, on standard error, a line for each resource:

```text
stateful <name> at <paths>, keyed by <field> (...), from data/<Model>.json: <operation> <role>; ...
stateless <operation>: <why>
to do on <operation>: <what to write>
<n> TODO(liar) marks; to list them, run grep -rn 'TODO(liar)' .
```

A stateless line says why, and is the place to add logic of your own. The last line counts the
marks. `liar import --dry-run` prints the report again and writes nothing.
