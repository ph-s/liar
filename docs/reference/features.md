# Reference: features

Everything liar does. Every feature is Experimental: it may change or be removed in any release,
without notice.

## Versions

liar's versions follow [Semantic Versioning](https://semver.org/), written `vMAJOR.MINOR.PATCH`.
liar is before 1.0, and under `0.y.z` anything may change at any time. A release that knowingly
breaks something raises the minor version and says so in its release notes. That is a signal, not
a promise.

One release answers the same request sequence from one client with the same bytes on every run
and machine. The order of concurrent clients' requests is not fixed. Between releases nothing is
promised: what a seed produces and the default clock may change too.

Only the latest release is supported. A fix ships as a new release.

## Features

### Commands

| feature | what it does | level |
|---|---|---|
| [`liar init`](commands.md#liar-init) | lists the examples, or copies one into a folder | Experimental |
| [`liar import`](commands.md#liar-import) | writes a mock from an OpenAPI 3.0, 3.1 or 3.2 spec, read from a file or a URL | Experimental |
| [`liar import --stateless`](commands.md#liar-import) | makes no resource stateful, so nothing a client writes is kept | Experimental |
| [`liar import --overwrite`](commands.md#liar-import) | replaces the files the import writes where they exist | Experimental |
| [`liar import --dry-run`](commands.md#liar-import) | prints what the import would write and report, and writes nothing | Experimental |
| [`liar serve`](commands.md#liar-serve) | serves a liar file over HTTP, and reloads it when a file changes | Experimental |
| [`liar serve --host`, `--port`](commands.md#liar-serve) | choose the address and port | Experimental |
| [`liar serve --strict`](commands.md#liar-serve) | ends the server on a router's error, or on a request a route rejected | Experimental |
| [`liar serve --quiet`, `--verbose`](commands.md#liar-serve) | log less, or log each whole exchange | Experimental |
| [`liar serve --no-reload`](commands.md#liar-serve) | serves the snapshot loaded at startup | Experimental |
| [`liar serve --cors-none`, `--cors-any`](commands.md#liar-serve) | answer a browser app on no origin, or on every origin, not only on loopback | Experimental |
| [`liar serve --send-to`, `--send-to-any`](commands.md#liar-serve) | let a route's `send` reach hosts beyond loopback | Experimental |
| [`liar serve --tls`](commands.md#liar-serve) | serves https with a self-signed certificate | Experimental |
| [`liar serve --tls-cert`, `--tls-key`](commands.md#liar-serve) | serve https with a certificate you provide | Experimental |
| [`liar serve --tls-ca`, `--tls-ca-key`](commands.md#liar-serve) | sign a certificate for whatever host name a client asks for | Experimental |
| [`liar mcp`](commands.md#liar-mcp) | serves the mock to an AI agent, as an MCP server on stdio | Experimental |
| [`liar check`](commands.md#liar-check) | exits `3` if the mock does not load or anything about it is reported | Experimental |
| [`liar check --json`](commands.md#liar-check) | prints the answer of the MCP `routes` tool | Experimental |
| [`liar test`](commands.md#liar-test) | runs the mock's `tests/` | Experimental |
| [`liar test --coverage`](commands.md#liar-test) | also lists what of the OpenAPI spec no test or record shows | Experimental |
| [`liar test --coverage --spec`](commands.md#liar-test) | reads another spec, from a file or a URL | Experimental |
| [`liar routes`](commands.md#liar-routes) | prints the route table and the router's warnings | Experimental |
| [`liar routes --json`](commands.md#liar-routes) | prints the answer of the MCP `routes` tool | Experimental |
| [`liar eval`](commands.md#liar-eval) | evaluates a Jsonnet file and prints the JSON | Experimental |
| [`liar eval --store`](commands.md#liar-eval) | gives the evaluation stored data from a file | Experimental |
| [`--var`, `--var-file`](commands.md#liar-serve) | bind `std.extVar` to a string or to a file's value | Experimental |
| [`--timeout`](commands.md#liar-serve) | limits how long an evaluation runs | Experimental |
| [`--clock`](commands.md#liar-serve) | sets the time the mock reads | Experimental |
| [`liar docs`](commands.md#liar-docs) | prints the agent skill, or one reference topic | Experimental |
| [`liar export skill`](commands.md#liar-export) | copies the agent skill out of the binary | Experimental |
| [`liar export libs`](commands.md#liar-export) | copies the built-in libraries out of the binary | Experimental |
| [`liar version`, `liar --version`](commands.md#liar-version) | print the build version | Experimental |
| `liar completion bash`, `liar completion zsh`, `liar completion fish`, `liar completion powershell` | print a shell completion script | Experimental |
| [`LIAR_` variables](commands.md#environment-variables) | set a flag from the environment | Experimental |
| [Exit codes](commands.md#exit-codes) | say how a command ended | Experimental |
| [Hints](commands.md#the-hint-after-an-error) | suggest a fix after an error | Experimental |

### The MCP tools

| feature | what it does | level |
|---|---|---|
| [`routes`](commands.md#the-tools) | answers the route table, the warnings and the base URL | Experimental |
| [`log`](commands.md#the-tools) | answers the requests the mock served | Experimental |
| [`store`](commands.md#the-tools) | answers the stored data, and can reset it | Experimental |
| [`test`](commands.md#the-tools) | runs the mock's tests, and can report coverage of its spec | Experimental |
| [`docs`](commands.md#the-tools) | answers the agent skill, or one reference topic | Experimental |

### The liar file

| feature | what it does | level |
|---|---|---|
| [The route table](router.md#the-route-table) | maps paths and methods to answers | Experimental |
| [Path patterns](router.md#path-patterns) | match literal segments and parameters | Experimental |
| [The envelope](router.md#the-envelope) | says what a route answers: status, headers, body and delay | Experimental |
| [`stream`](router.md#streaming-a-response-stream) | sends a response as chunks over time | Experimental |
| [`send`](router.md#calling-back-send) | sends requests after the response, such as a webhook | Experimental |
| [`proxy`](router.md#forwarding-a-request-proxy) | forwards a request to another server | Experimental |
| [The `store` field](router.md#remembering-a-write-store) | remembers what a client writes | Experimental |
| [The request](router.md#the-request) | gives a route what the client sent | Experimental |
| [`store::`](router.md#remembering-a-write-store) | holds the initial data | Experimental |
| [`checks::`](router.md#checks-what-the-data-is-checked-against) | reports problems in the data at every load | Experimental |
| [`onError::`](router.md#your-apis-error-shape-onerror) | shapes liar's client errors like your API's | Experimental |
| [`/_liar/store`](router.md#the-reserved-path-_liar) | reads and resets the stored data over HTTP | Experimental |
| [The `Liar` marker](router.md#errors-and-the-liar-marker) | marks each response liar made itself | Experimental |

### The built-in libraries

| feature | what it does | level |
|---|---|---|
| [`liar/api.libsonnet`](builtins.md#liarapilibsonnet) | serves collections: lists, paging, sorting and writes | Experimental |
| [`liar/store.libsonnet`](builtins.md#liarstorelibsonnet) | reads the stored data by collection | Experimental |
| [`liar/errors.libsonnet`](builtins.md#liarerrorslibsonnet) | builds responses by status | Experimental |
| [`liar/http.libsonnet`](builtins.md#liarhttplibsonnet) | answers a request as an operation declares it, or rejects one the client got wrong | Experimental |
| [`liar/rand.libsonnet`](builtins.md#liarrandlibsonnet) | draws values from a seed | Experimental |
| [`liar/schema.libsonnet`](builtins.md#liarschemalibsonnet) | checks a value against a JSON Schema | Experimental |
| [`liar/time.libsonnet`](builtins.md#liartimelibsonnet) | reads the mock's clock and works with times | Experimental |
| [`liar/uuid.libsonnet`](builtins.md#liaruuidlibsonnet) | makes UUIDs | Experimental |
| [`liar/crypto.libsonnet`](builtins.md#liarcryptolibsonnet) | computes hashes and signatures | Experimental |
| [`liar/jwt.libsonnet`](builtins.md#liarjwtlibsonnet) | signs and verifies JSON Web Tokens | Experimental |
| [`liar/url.libsonnet`](builtins.md#liarurllibsonnet) | parses and builds URLs | Experimental |
| [`liar/jsonpatch.libsonnet`](builtins.md#liarjsonpatchlibsonnet) | applies JSON Patch | Experimental |
