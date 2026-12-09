# Guide: running liar in CI and test suites

A suite must be able to start the mock, trust it and stop it. `--strict` makes a broken router a
loud failure instead of a stream of `500`s.

<!-- liar:root /home/you/ci -->

## Start it, wait for it, stop it

```sh
liar serve -q --strict --port 0 2> serve.log &
server=$!
until port=$(sed -n 's/.*listening on .*:\([0-9]*\)$/\1/p' serve.log); [ -n "$port" ]; do
  kill -0 "$server" 2>/dev/null || { cat serve.log; exit 1; }
  sleep 0.1
done

# ... run the tests against http://127.0.0.1:$port ...

kill "$server"
```

`--port 0` takes a free port, and the `liar: listening on` line says which, so two runs never
collide. `-q` turns off the request log.

**`--strict` makes this safe.** By default a router that does not load leaves the server running,
answering each request with the error as a `500`. That suits a desk, but in CI the failing test is
far from the typo. With `--strict`, a router that does not load fails the start with exit status 3:

<!-- liar:write liar.jsonnet -->
```jsonnet
{ '/ok': { GET: { body: 1 } }
```

<!-- liar:run -->
```sh
$ liar serve --strict --port 0; echo $?
RUNTIME ERROR: /home/you/ci/liar.jsonnet:2:1 Expected a comma before next field
	<liar:routes>:2:16-50	thunk <router> from <$>
	<liar:routes>:3:20-26	thunk from <thunk <t> from <$>>
	<liar:routes>:3:11-27	thunk <t> from <$>
	<liar:routes>:6:14-15	object <anonymous>
	Field "routes"	
	During manifestation	

3
```

`--strict` also ends the server after the first error a route raises, such as a division by zero,
with exit status 3. So a `5xx` your test sees is one your mock meant. A request a route rejects
with [`http.reject`](validation.md#the-components-mistake-in-a-test-httpreject) ends it with exit
status 5, and an [`internal-error`](../reference/router.md#errors-and-the-liar-marker), a bug in
liar, with exit status 1.

## Check the mock itself in a step of its own

`liar check` and `liar test` hold the mock to account before a suite uses it. Neither starts a
server.

```yaml
steps:
  - run: liar check
  - run: liar test
```

<!-- liar:write liar.jsonnet -->
```jsonnet
{ '/ok': { GET: { body: { ok: true } } } }
```

<!-- liar:write tests/ok.test.json -->
```json
{
  "cast": "One endpoint, which is always up.",
  "tests": [
    { "name": "the health check answers", "steps": [{ "method": "GET", "path": "/ok", "status": 200 }] },
    { "name": "a write is refused", "steps": [{ "method": "POST", "path": "/ok", "status": 405 }] }
  ]
}
```

<!-- liar:run -->
```sh
$ liar check; echo $?
0
$ liar test; echo $?
tests: 2 of 2 passed
0
```

`liar check` exits `3` when the router does not load or it reports anything, such as a record that
breaks its schema. `liar test` exits `3` when a test fails, a file does not read, or `tests/` holds
no test; with `--coverage`, also while part of the spec is open.
[Exit codes](../reference/commands.md#exit-codes) has every status.

## Settings from the environment

Every flag of `liar serve` has an environment variable, `LIAR_` and the flag's name in capitals,
so a CI job can keep its settings in `env:` and run a bare `liar serve`:

```yaml
env:
  LIAR_STRICT: "1"
  LIAR_QUIET: "1"
  LIAR_PORT: "0"
  LIAR_VAR_scenario: empty
```

A flag still wins over its variable, and an empty variable counts as unset. A misspelt `LIAR_`
name is a warning that names the variable it may have meant.
[The commands reference](../reference/commands.md#environment-variables) has the rules and every
variable.

## Run it from the container image

A job that has Docker and no liar runs the image `ghcr.io/ph-s/liar`. It holds liar and nothing
else, starts `liar serve` by default, and serves the `liar.jsonnet` in its working directory. It
sets `LIAR_HOST=0.0.0.0`: liar listens on `127.0.0.1` by default, which a published port cannot
reach inside a container. The image names no folder of its own, so give it the mock's folder.

**Mount the mock** to serve a checkout as it is, and reload it on every save:

```sh
docker run --rm -v "$PWD:$PWD" -w "$PWD" -p 8080:8080 -e LIAR_STRICT=1 ghcr.io/ph-s/liar
```

The folder is mounted at its own path, so the paths in liar's messages are the ones on your
machine. Any other command runs the same way, for example `liar check`:

```sh
docker run --rm -v "$PWD:$PWD" -w "$PWD" ghcr.io/ph-s/liar check
```

**Build an image of the mock** to give a test environment a fixed version of it. Name the folder
after the mock:

```dockerfile
FROM ghcr.io/ph-s/liar:v0.0.1
WORKDIR /payments-mock
COPY . .
```

In a compose file, the settings go in `environment:`, and a mounted mock needs `working_dir:`:

```yaml
services:
  payments:
    image: ghcr.io/ph-s/liar
    volumes:
      - ./payments-mock:/payments-mock:ro
    working_dir: /payments-mock
    environment:
      LIAR_STRICT: "1"
    ports:
      - "8080:8080"
```

The image's tags are each release, `vX.Y.Z`, its minor version, `vX.Y`, and `latest`.
[With the liar plugin](../with-the-plugin.md#load-it-in-place-of-the-real-api) writes these
files for a mock.

## Time limits

`--timeout` bounds one evaluation, 30 seconds by default: past it, `liar serve` answers `504` and
`liar eval` exits 4.

[Structuring a mock](../structuring.md#scenarios-letting-a-caller-choose-the-answer) covers
`--var`, to pick a scenario at startup.
