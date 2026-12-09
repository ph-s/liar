<!-- cli-flags init -->
| flag | variable | meaning |
|---|---|---|
<!-- /cli-flags -->

<!-- cli-flags import -->
| flag | variable | meaning |
|---|---|---|
| `--stateless` | none | make no resource stateful: every operation answers as the spec describes, and nothing a client writes is kept |
| `--overwrite` | none | replace the files this import writes where they exist, the copy of a fetched spec included; any other file is left as it is |
| `--dry-run` | none | print the files the import would write and what it would report, and write nothing |
<!-- /cli-flags -->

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

<!-- cli-flags mcp -->
| flag | variable | meaning |
|---|---|---|
| `--host address` | `LIAR_HOST` | listen on this address; 0.0.0.0 accepts connections from other machines; `127.0.0.1` by default |
| `--port port` | `LIAR_PORT` | listen on this port; by default any free one, which the routes tool names |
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

<!-- cli-flags check -->
| flag | variable | meaning |
|---|---|---|
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | none | stop loading the router after this long and exit 4, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | none | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
| `--json` | none | print the answer the MCP tool routes gives, as JSON, on stdout |
<!-- /cli-flags -->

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

<!-- cli-flags routes -->
| flag | variable | meaning |
|---|---|---|
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | none | stop loading the router after this long and exit 4, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | none | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
| `--json` | none | print the answer the MCP tool routes gives, as JSON, on stdout |
<!-- /cli-flags -->

<!-- cli-flags eval -->
| flag | variable | meaning |
|---|---|---|
| `--var name=value` | `LIAR_VAR_<name>` | bind std.extVar('name') to the string value, given as name=value; repeatable |
| `--var-file name=file` | `LIAR_VAR_FILE_<name>` | bind std.extVar('name') to the value of file, which is evaluated as Jsonnet (JSON is Jsonnet), not read as text; given as name=file, the path relative to where liar runs; repeatable |
| `--timeout d` | none | stop the evaluation after this long and exit 4, as a duration d such as 5s; 0 for no timeout; `30s` by default |
| `--clock instant` | none | what time.now() answers and jwt.verify checks exp and nbf against, frozen at an RFC 3339 instant; start freezes it when liar starts, and real follows the machine's clock, so a route that reads it no longer answers the same request with the same bytes; `2025-04-01T12:34:56Z` by default |
| `--store file` | none | what liar/store.libsonnet answers, from file, which is evaluated as Jsonnet (JSON is Jsonnet) to collection → key → record; without it, reading the data is an error |
<!-- /cli-flags -->

<!-- cli-flags docs -->
| flag | variable | meaning |
|---|---|---|
<!-- /cli-flags -->

<!-- cli-flags export -->
| flag | variable | meaning |
|---|---|---|
<!-- /cli-flags -->

<!-- cli-flags version -->
| flag | variable | meaning |
|---|---|---|
<!-- /cli-flags -->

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
