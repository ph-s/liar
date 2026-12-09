# Reference: commands

`liar --help` lists the commands, and `liar <command> --help` prints one command's flags and exit
codes. The flag tables here say what `--help` says.

<!-- liar:root /home/you/probe -->

Flags take two dashes, `--port 8080` or `--port=8080`. Only `-h`, `-q` and `-v` have one letter.
The file a command reads is `liar.jsonnet` unless you name another. A command prints its answer
on standard output, and warnings and errors on standard error.

## `liar init`

```text
liar init [example] [dir]
```

With no example, lists the examples. With one, copies its files into `dir`, the current folder
by default. It never overwrites a file. [Examples](../examples.md) describes each.

## `liar import`

```text
liar import [--stateless] [--overwrite] [--dry-run] <spec> [dir]
```

Writes a mock into `dir` from an OpenAPI 3.0, 3.1 or 3.2 spec, a file or an `http` or `https` URL.
`dir` is the current folder by default. A spec from a URL is kept in `spec/`. It never overwrites a
file unless `--overwrite` is given. The files are [the framework's layout](framework.md#the-layout),
and what they answer is [the import's rules](import.md). [From an OpenAPI spec](../from-a-spec.md)
walks through one.

<!-- cli-flags import -->
| flag | variable | meaning |
|---|---|---|
| `--stateless` | none | make no resource stateful: every operation answers as the spec describes, and nothing a client writes is kept |
| `--overwrite` | none | replace the files this import writes where they exist, the copy of a fetched spec included; any other file is left as it is |
| `--dry-run` | none | print the files the import would write and what it would report, and write nothing |
<!-- /cli-flags -->

## `liar serve`

```text
liar serve [file] [flags]
```

Serves the mock, by default the first of `liar.jsonnet`, `liar.json`, `.liar/liar.jsonnet` and
`.liar/liar.json` that exists. It prints `liar: listening on <address>` and logs each request on
one line.

<!-- cli-flags serve -->
| flag | variable | meaning |
|---|---|---|
| `--host address` | `LIAR_HOST` | listen on this address; 0.0.0.0 accepts connections from other machines; `127.0.0.1` by default |
| `--port port` | `LIAR_PORT` | listen on this port; 0 for any free one, which the listening line names; `8080` by default |
| `--strict` | `LIAR_STRICT` | end the server on a router's error, at startup or at a later request, which still gets the error as its 500, and exit 3; or on a request a route rejected, and exit 5; or on an internal error of liar's, and exit 1 |
| `-q`, `--quiet` | `LIAR_QUIET` | do not log requests |
| `-v`, `--verbose` | `LIAR_VERBOSE` | log each request's headers, bodies and std.trace output as one block; prints Authorization and every other header verbatim, so keep it to a loopback mock; cannot be combined with --quiet |
| `--no-reload` | `LIAR_NO_RELOAD` | do not watch the liar file and its imports; serve the snapshot loaded at startup |
| `--cors-none` | `LIAR_CORS_NONE` | answer no CORS preflight and add no CORS headers; by default a browser app on a loopback origin, such as <http://localhost:3000>, can call the mock and a page from any other site cannot; cannot be combined with --cors-any |
| `--cors-any` | `LIAR_CORS_ANY` | answer CORS for a browser app on every origin, not only loopback, so any web page that can reach the mock can read its routes, though never /_liar/; cannot be combined with --cors-none |
| `--send-to host` | `LIAR_SEND_TO` | let a route's send reach this host as well as loopback, on any port, or on one as host:port such as app:3000; comma-separated or repeated |
| `--send-to-any` | `LIAR_SEND_TO_ANY` | let a route's send reach every host, not only loopback; cannot be combined with --send-to |
| `--tls` | `LIAR_TLS` | serve https with a self-signed certificate generated at startup, for localhost, 127.0.0.1 and ::1; clients must skip verification (curl -k), or use --tls-ca for a certificate they can trust |
| `--tls-cert file` | `LIAR_TLS_CERT` | serve https with this PEM certificate file, e.g. one from mkcert; needs --tls-key |
| `--tls-key file` | `LIAR_TLS_KEY` | the PEM private key file for --tls-cert |
| `--tls-ca file` | `LIAR_TLS_CA` | serve https with a certificate signed from this PEM certificate authority file for whatever host name a client asks for, e.g. mkcert's rootCA.pem, so a client trusting it verifies any name it reaches the mock by; needs --tls-ca-key |
| `--tls-ca-key file` | `LIAR_TLS_CA_KEY` | the PEM private key file for --tls-ca |
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | `LIAR_TIMEOUT` | stop a request's evaluation after this long and answer 504, and bound loading the router the same way, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | `LIAR_CLOCK` | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
<!-- /cli-flags -->

`mcp`, `check`, `test`, `routes` and `eval` take `--var`, `--var-file` and `--clock` too.

**A broken file does not stop the server.** It answers every request with the error, as a `500`,
until you fix the file. In CI, `--strict` makes it exit `3` instead.

**It reloads on every save** of the file or anything it imports, unless `--no-reload` is given.

With `--host 0.0.0.0`, anyone who can reach the port can call the mock, and read and reset its
data at [`/_liar/store`](router.md#the-reserved-path-_liar).

## `liar mcp`

```text
liar mcp [file] [flags]
```

Serves the same mock to a coding agent, as an MCP server on standard input and output, and over
HTTP beside it on a free port, which the `routes` tool names. It takes every flag `serve` takes.
[With a coding agent](../with-an-agent.md#connect-liar-mcp) sets it up.

### The tools

Each tool answers what a command or a `curl` to the mock answers:

| tool | its twin | answers |
|---|---|---|
| `routes` | `liar routes`, `liar check` | the mock's address, its routes and its warnings |
| `log` | `liar serve -v` | the requests the mock answered, with their headers, bodies and `std.trace` output |
| `store` | `curl <base>/_liar/store` | the data the mock holds; `{"reset": true}` puts it back to the start |
| `test` | `liar test` | the result of the mock's tests; `{"coverage": true}` adds what of the spec they do not show |
| `docs` | `liar docs` | the agent skill |

## `liar check`

```text
liar check [file] [flags]
```

Exits `3` when the mock does not load or anything about it is reported: a route written in
another router's syntax, a record in `data/` that breaks its schema
([checking the records](framework.md#checking-the-records)), or an imported file with an error
that Jsonnet would report only when a request reaches a route that reads it. Each problem is a warning on
standard error. Run it in CI and after each edit.

<!-- cli-flags check -->
| flag | variable | meaning |
|---|---|---|
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | none | stop loading the router after this long and exit 4, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | none | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
| `--json` | none | print the answer the MCP tool routes gives, as JSON, on stdout |
<!-- /cli-flags -->

## `liar test`

```text
liar test [file] [flags]
```

Runs the tests in `tests/` against the mock, without starting a server, and prints a line per
failed step and a count. It exits `3` when a test fails or there is none. With `--coverage`, it
also lists what of the OpenAPI spec no test shows. [Tests and coverage](test.md) has what a test
holds.

<!-- cli-flags test -->
| flag | variable | meaning |
|---|---|---|
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | none | stop loading the router after this long and exit 4, and answer a step that runs this long 504, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | none | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
| `--coverage` | none | also list each element of the OpenAPI spec no test or record shows, and exit 3 while one is open |
| `--spec file` | none | with --coverage, read this spec, a file or an http or https URL, in place of the one the router names |
<!-- /cli-flags -->

## `liar routes`

```text
liar routes [file] [flags]
```

Prints the route table, in the order a request's path is tried, and the warnings `liar check`
prints. It starts no server.

<!-- cli-flags routes -->
| flag | variable | meaning |
|---|---|---|
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | none | stop loading the router after this long and exit 4, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | none | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
| `--json` | none | print the answer the MCP tool routes gives, as JSON, on stdout |
<!-- /cli-flags -->

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/users/{id}': { GET(req): { body: { id: req.path.id } } },
  '/users/me': { GET: { body: { id: 'me' } } },
}
```

<!-- liar:run -->
```sh
$ liar routes
GET  /users/me
GET  /users/{id}
```

## `liar eval`

```text
liar eval [file] [flags]
```

Evaluates one Jsonnet file and prints the JSON. It starts no server. A route that reads written data
reads it from the file `--store` names, in the shape [`GET /_liar/store`](router.md#the-reserved-path-_liar)
answers. [Debugging a mock](../guides/debugging.md#liar-eval-testing-one-piece-without-a-server)
shows both.

<!-- cli-flags eval -->
| flag | variable | meaning |
|---|---|---|
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | none | stop the evaluation after this long and exit 4, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | none | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
| `--store file` | none | what liar/store.libsonnet answers, from file, which is evaluated as Jsonnet (JSON is Jsonnet) to collection → key → record; without it, reading the data is an error |
<!-- /cli-flags -->

<!-- liar:write value.jsonnet -->
```jsonnet
{ who: std.extVar('who') }
```

<!-- liar:run -->
```sh
$ liar eval value.jsonnet --var who=alice
{
  "who": "alice"
}
```

## `liar docs`

```text
liar docs [topic]
```

Prints the agent skill, the text `liar mcp` gives an agent. A topic, `router`, `builtins` or
`import`, prints one of its reference pages.

## `liar export`

```text
liar export skill [dir]
liar export libs [dir]
```

`liar export skill` writes the agent skill into `dir`, which is `.agents/skills/liar` by default.
It is for an agent that reads skills from files. `liar export libs` writes the built-in libraries
into `.liar/lib/liar/`, where your editor finds them. Running either again replaces the copy.

A Jsonnet language server, such as
[`jsonnet-language-server`](https://github.com/grafana/jsonnet-language-server), cannot find a
`liar/` import, which the binary serves. Export the libraries, and add the folder to its search
path:

```sh
liar export libs
jsonnet-language-server --jpath .liar/lib
```

liar warns when the copy is older than the binary; export it again.

## `liar version`

Prints the version.

## Environment variables

Each flag of `serve` and `mcp` has a variable: `LIAR_` and the flag's name in capitals, `-` as
`_`. `--port` is `LIAR_PORT`. `LIAR_VAR_<name>` and `LIAR_VAR_FILE_<name>` set `--var` and
`--var-file` for every command, and `LIAR_FILE` names the file. A flag on the command line wins
over its variable, and an empty variable counts as unset. A misspelt `LIAR_` name is a warning
that names the one it may have meant.

<!-- cli-env -->
| variable | sets | read by |
|---|---|---|
| `LIAR_CLOCK` | `--clock` | serve, mcp |
| `LIAR_CORS_ANY` | `--cors-any` | serve, mcp |
| `LIAR_CORS_NONE` | `--cors-none` | serve, mcp |
| `LIAR_FILE` | the file, when none is named | serve, mcp, check, test, routes, eval |
| `LIAR_HOST` | `--host` | serve, mcp |
| `LIAR_NO_RELOAD` | `--no-reload` | serve, mcp |
| `LIAR_PORT` | `--port` | serve, mcp |
| `LIAR_QUIET` | `--quiet` | serve, mcp |
| `LIAR_SEND_TO` | `--send-to` | serve, mcp |
| `LIAR_SEND_TO_ANY` | `--send-to-any` | serve, mcp |
| `LIAR_STRICT` | `--strict` | serve, mcp |
| `LIAR_TIMEOUT` | `--timeout` | serve, mcp |
| `LIAR_TLS` | `--tls` | serve, mcp |
| `LIAR_TLS_CA` | `--tls-ca` | serve, mcp |
| `LIAR_TLS_CA_KEY` | `--tls-ca-key` | serve, mcp |
| `LIAR_TLS_CERT` | `--tls-cert` | serve, mcp |
| `LIAR_TLS_KEY` | `--tls-key` | serve, mcp |
| `LIAR_VAR_<name>` | `--var` | serve, mcp, check, test, routes, eval |
| `LIAR_VAR_FILE_<name>` | `--var-file` | serve, mcp, check, test, routes, eval |
| `LIAR_VERBOSE` | `--verbose` | serve, mcp |
<!-- /cli-env -->

`serve` and `mcp` also read `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`, for a
[proxy route](router.md#forwarding-a-request-proxy) and a [`send`](router.md#calling-back-send).

## The hint after an error

When a Jsonnet error has a likely cause, such as `std.sortBy`, which does not exist, liar prints
one more line after it, starting `liar: hint:`:

```text
liar: hint: std has no sortBy; nearest in std: sort; for sortBy, use api.sortBy from liar/api.libsonnet
```

## Exit codes

| code | meaning |
|---|---|
| 0 | ok |
| 1 | a failure on liar's side, such as a port in use; or a refusal to overwrite a file |
| 2 | usage: an unknown command or flag, or a value that does not parse |
| 3 | what liar was given is wrong: a file that is missing or does not load, a warning from `check`, a failed test, a spec that cannot be read |
| 4 | an evaluation ran past `--timeout` |
| 5 | under `--strict`, a route rejected a request with `http.reject` |
