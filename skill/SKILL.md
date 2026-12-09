---
name: liar
description: >-
  Stand up a fake HTTP API with liar, a mock server configured in Jsonnet, and read back exactly
  what your code sent to it. Use when code you are writing calls an HTTP service that is not
  built yet or not reachable from this sandbox, when you are handed an OpenAPI spec to mock, or
  when you need to see the request a client made without writing a listener.
license: Apache-2.0
compatibility: Requires the liar binary on PATH; every command here runs it.
---

# Driving liar

liar is a mock API server configured in [Jsonnet](https://jsonnet.org). It does two jobs, and
this file is the checklist for both. Before you write your first route, run `liar docs router`
once. With MCP, call the `docs` tool with topic `router`. It prints the full shape of the router
file, and the Jsonnet habits that fail here.

1. **Fake a dependency.** A backend that is not written yet, or an API you cannot reach from
   this sandbox.
   - If you have an OpenAPI 3.0, 3.1 or 3.2 spec, run `liar import <spec>` first.
   - If not, run `liar init <closest example>`.

   Then edit the mock. Serve it. Point your code at it.
2. **See what your own code sent.** The method, path, headers and body that left your code.
   You cannot reconstruct this from the liar file and a `curl` of your own.

<!-- liar:root /home/you/mock -->

**First, read `liar --help`.** `--help` on any command is the truth about this build. If
a flag is not in that output, it does not exist. Do not guess a flag from a similar tool or an
older example. Flags take two dashes (`--port`). The only one-letter flags are `-h`, `-q` and `-v`.

## Job 1: fake a dependency

**`liar init`** lists the examples this binary carries, a line each, and `liar init <name>` copies
one into the current folder: a `liar.jsonnet` that already serves, and the files it imports. It
refuses to overwrite a file that exists, and names it. Every example has the shape below.

**Have an OpenAPI spec?** `liar import` serves every operation in the spec's own shapes and
statuses. Where the spec shows a whole resource, it keeps what clients write. It seeds `data/`
and `tests/`. It does not write the logic that the spec states only in words, or test data that
fits together. Those are yours to write, in this order:

1. **Read the report that `liar import` prints**, before you edit anything. `--dry-run` prints it
   again.
   - A `stateful` line keeps what clients write. **Write no logic for its reads and writes.**
     Write only each write's `compute`, which sets fields, and its `refuse`, which returns a
     declared status.
   - A `stateless` line keeps nothing, and gives the reason.
   - A line that names the spec's error schema means that liar's own `400`, `404`, `405` and
     `413` already answer in it.
2. **If the folder is in git, commit what `liar import` wrote before you edit it.** A diff then
   shows your edits alone. If you may not commit, ask the person to.
3. **Add records to `data/`.** For the full order of work, run `liar docs import`.
4. **After each edit to `data/`, run `liar check`.** With MCP, call the `routes` tool. **Fix every
   warning.** A misspelt field is not an error anywhere else: liar serves the model's own
   value in its place.
5. **Do what each `// TODO(liar):` line says.** To list them, run `grep -rn 'TODO(liar)' .`.
   After you write its code, replace the mark with one comment on what you decided where the
   spec is silent. If you decided nothing, delete it. Do not restate the code.
6. **Add tests to `tests/`. Run `liar test --coverage`.** With MCP, call the `test` tool with
   `coverage`. It lists each failed test step, then each element of the spec no test or record
   shows: a status, an enum value, a relation. Do steps 3 to 6 again until it exits `0`.

To correct a misread spec, run `liar import --help`. To take in a new version, run
`liar docs import`.

### The liar file

`liar.jsonnet` evaluates to an object: each key a path pattern, each value a method mapped to
an **envelope**: `{ status, headers, body, delay }`. Put fixture data in its own file. Read it
with a plain `import`:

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

### Gotchas

Jsonnet is not JavaScript, and a habit that carries over wrong costs more than anything else
here.

- **A path parameter is a string.** `req.path.id` is `'2'`, never `2`. Compare it with
  `std.toString(u.id)`, as `/users/{id}` does. If you compare it with the number, the route
  silently answers 404.
- **A repeated query key**, `?status=paid&status=shipped`, is its first value in
  `req.query.status`; `req.queryAll.status` has every value, `['paid', 'shipped']`.
- **A field that an object does not have is an error, not `null`.** The route answers `500`. To
  read a field that a request can leave out, use `std.get(req.query, 'sort')`.
- **`std.sort` takes a key function of one element, not a comparator of two.** To sort rows, use
  `api.sortBy` from `liar/api.libsonnet`: `api.sortBy(orders, ['-total', 'id'])` is total
  descending, ties by ascending id.
- To list every member of each `liar/` library, run `liar docs builtins`. `std.objectFields`
  answers `[]` for them.
- **Do not guess a `std` function.** There is no regex and no `toNumber`. After an error at a
  function or a field that does not exist, liar prints a hint that names what to write. It does
  the same for an `error` key without quotes.
- **liar answers some requests itself, before any route runs**: a malformed JSON body (`400`), a
  path or method nothing matches (`404`, `405`), a body past 1 MiB (`413`), all as
  `{"error": …}`. The router's hidden `onError::` gives them the API's shape (`liar docs router`).
- **A Jsonnet error names the file, line and column, verbatim.** Fix the line it names. In a
  report, quote the error unedited. Do not summarize it.

Two of them, as liar reports them:

<!-- liar:write sort.jsonnet -->
```jsonnet
std.sort([3, 1, 2], function(a, b) a < b)
```

<!-- liar:write field.jsonnet -->
```jsonnet
local req = { query: { status: 'paid' } };
{ sort: req.query.sort }
```

<!-- liar:run -->
```sh
$ liar eval sort.jsonnet
RUNTIME ERROR: Missing argument: b
	/home/you/mock/sort.jsonnet:1:1-42	$
	<liar:eval>:1:1-37	$
	During evaluation	

$ liar eval field.jsonnet
RUNTIME ERROR: Field does not exist: sort
	/home/you/mock/field.jsonnet:2:9-23	object <anonymous>
	Field "sort"	
	During manifestation	

liar: hint: req.query has no field sort; if the field can be absent, read it with std.get(req.query, 'sort'), which gives null, not an error
```

`liar docs router` has the other habits, each with the error it produces.

For **timestamps, ids, tokens and links**, use liar's libraries, not your own Jsonnet:
`liar/time.libsonnet`, `liar/uuid.libsonnet`, `liar/jwt.libsonnet`, `liar/crypto.libsonnet` (HMAC)
and `liar/url.libsonnet`. The clock is frozen: `time.now()` is `2025-04-01T12:34:56Z` unless
`--clock` says otherwise, so the mock still answers the same bytes.

### Make sure it loads, without binding a port

<!-- liar:run -->
```sh
$ liar routes
GET   /users/{id}
GET   /account
GET   /health
GET   /plain
GET   /users
POST  /widgets
```

Most specific pattern first, which is also the order they are matched in. A file that does not
load prints the error here instead, and nothing starts.

It also warns on stderr of what you probably did not mean (an Express `:id` or `*`, a lowercase
`get`), naming what to write instead. The route still serves as written.

### Run it as an MCP server

`liar mcp [file]` serves the router **and** speaks MCP on stdin and stdout. If you have an MCP
client, use it. It owns the mock's lifecycle, so there is no process to background and no port
to discover, and it exits when your session does. It takes every `liar serve` flag, and
serves on a free loopback port unless `--port` names one.

Three tools, each the twin of a shell command:

- **`routes`**: the route table `liar routes` prints, the same `warnings` it writes to stderr,
  problems in `data/` included, `valid` when there are none, any load error verbatim, and
  `baseURL`, the address to point your code at. Call it after each edit to `data/` or a route.
- **`log`**: what the mock answered, for job 2. See below.
- **`store`**: the data the mock has stored, as `curl <baseURL>/_liar/store` answers it. With
  `reset: true` it puts the data back to the router's initial store, and `req.count` with it, as
  `curl -X DELETE <baseURL>/_liar/store` does. Between tests that write, reset the store
  this way. Do not restart the mock.

### Run it from a shell

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

If something else can hold the port, such as a parallel worktree or a second mock, use
`--port 0`. Read the port from the `listening on` line.

When you are done, stop the process. Do not use `kill %1` or `pkill -f`. `kill %1` does not
work across shell calls, and a `pkill -f` pattern can match the shell that runs it. Do as this
block does. Write the pid to a file. Kill that pid. Make sure the port is free. Remove the files.

```sh
liar serve --port 0 >liar.log 2>&1 & echo $! > liar.pid
kill "$(cat liar.pid)"; sleep 0.2; ss -ltn | grep -q ":$PORT " && echo still up || echo stopped
rm liar.pid liar.log
```

Hot reload is on by default: edit `liar.jsonnet` and the next request is answered from the new
file, with no restart (`--no-reload` freezes the snapshot at startup). A file that stops
loading does not take the server down: every request answers with the error until you fix it,
unless you asked for `--strict`.

<!-- liar:run -->
```sh
$ curl -s localhost:8080/health
{"status":"ok"}
$ curl -s localhost:8080/users/2
{"email":"bob@example.com","id":2,"name":"Bob Baker"}
$ curl -s localhost:8080/users/99
{"detail":"not found","id":"99","status":404,"title":"Not Found","type":"about:blank"}
$ curl -s localhost:8080/plain
hello
$ curl -s -X POST -H 'Content-Type: application/json' -d '{"name":"gadget"}' localhost:8080/widgets
{"id":"w1","name":"gadget"}
$ curl -s localhost:8080/account
{"detail":"authentication required","status":401,"title":"Unauthorized","type":"about:blank"}
$ curl -s -H 'Authorization: Bearer s3cret' localhost:8080/account
{"plan":"pro"}
```

## Job 2: see what your own code sent

If your code called the mock and something is wrong, look at what left your code. Do this before
you change the liar file. The request log shows exactly what liar received. You need no listener
and no route: a mock with no liar file logs every request too.

**Over MCP:** call the **`log`** tool. It returns the requests the mock answered, oldest first,
each with the method, path, request headers and body, the response it got, which route it
matched, the `Liar` marker if liar answered it itself, and any `std.trace` output, plus a
`cursor`. To get only what is new, pass that cursor as `after` in the next call.

**From a shell:** `-v` logs the same exchange to the server's stderr (headers, bodies and trace,
one block per request). Redirect it to a file. Read the file after the request:

<!-- liar:stop -->

<!-- liar:run -->
```sh
$ liar serve -v --port 0 >liar.log 2>&1 & until grep listening liar.log >/dev/null 2>&1; do sleep 0.1; done; curl -s -o /dev/null -X POST -H 'Content-Type: application/json' -d '{"name":"gadget"}' "127.0.0.1:$(sed -n 's/.*listening on .*://p' liar.log)/widget"; kill %1
$ grep -e '^< POST' -e '^< Content-Type' -e '^{' liar.log
< POST /widget HTTP/1.1
< Content-Type: application/json
{"name":"gadget"}
{"detail":"no route matches POST /widget","nearest":["/widgets"],"status":404,"title":"Not Found","type":"about:blank"}
```

The body was right, the path was `/widget`, and liar named the route it should have been. Use `-v` only on a loopback mock. It prints `Authorization` and every
other header verbatim.

## Reading liar's own answers

### `nearest`: a 404 that names the route you meant

A 404 liar produced because nothing matched carries a `nearest` field listing the closest
patterns in your file, as above. Read it before you edit the router.

### `Liar`: whose response is this?

Every response liar produces **itself** (nothing matched, a malformed body, a router that
will not load) carries a `Liar` header naming which kind. A response without one came from
your liar file, code the mock is only relaying. That includes a 404 your own route returns on
purpose:

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s -i localhost:8080/users/99 | grep -iE '^(HTTP|liar)'
HTTP/1.1 404 Not Found
$ curl -s -i localhost:8080/nope | grep -iE '^(HTTP|liar)'
HTTP/1.1 404 Not Found
Liar: not-found
```

Both are `404`. Only the second is liar's own. A test that checks the status code alone
cannot tell "my route decided this is not found" from "no route matches this request at all".

Do not write a route for a request body that is not valid JSON. liar answers it itself, and it
never reaches your router.

<!-- liar:run -->
```sh
$ curl -s -i -X POST -H 'Content-Type: application/json' -d '{nope' localhost:8080/widgets | grep -iE '^(HTTP|liar)'
HTTP/1.1 400 Bad Request
Liar: bad-request
$ curl -s -X POST -H 'Content-Type: application/json' -d '{nope' localhost:8080/widgets
{"detail":"request body is not valid JSON: invalid character 'n' looking for beginning of object key string","status":400,"title":"Bad Request","type":"about:blank"}
```

A route that reads `req.body` can trust it parsed. `onError::` reshapes this answer (see
*Gotchas*); `liar import` writes one when the spec's errors share a schema.

A `500` marked `config-error` is your router's fault; its body is Jsonnet's own error. One marked
`rejected` is a route's `http.reject`: fix the client code. One marked `internal-error` is liar's
fault: do not edit the router; report what liar's stderr says.

<!-- liar:stop -->

## Before you call it done

- Does `liar check` (the `routes` tool's `valid`) exit `0`?
- Is the mock stopped, or owned by a session that will stop it?
- If a request failed, did you read `nearest` and `Liar` before editing the router?
- If a command failed, is the error in your report liar's own text, unedited?
