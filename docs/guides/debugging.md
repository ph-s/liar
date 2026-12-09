# Guide: debugging a mock

Read the error instead of guessing, test one piece at a time with `liar eval`, and know the one
place where a route's caching can surprise you.

<!-- liar:root /home/you/shop -->

## Read the error first

liar never rewrites a Jsonnet error: file, line, column and import stack, exactly as Jsonnet
produced it. The first line says what kind of mistake it is. One kind takes the whole file down,
and the other only the route that hit it.

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/ok': { GET: { body: 1 } },
  '/broken': { GET: { body: someUndefinedVariable } },
}
```

<!-- liar:run -->
```sh
$ liar routes; echo $?
RUNTIME ERROR: /home/you/shop/liar.jsonnet:3:29-50 Unknown variable: someUndefinedVariable
	<liar:routes>:2:16-52	thunk <router> from <$>
	<liar:routes>:3:20-26	thunk from <thunk <t> from <$>>
	<liar:routes>:3:11-27	thunk <t> from <$>
	<liar:routes>:6:14-15	object <anonymous>
	Field "routes"	
	During manifestation	

3
```

The first line is the error and where it is: file, line and columns. The lines under it are the
stack. Those that start `<liar:routes>` are liar's own code that loads the file, and you can skip
them.

An unknown name fails the *whole file*, even for `liar routes`, which never calls a handler.
Compare a runtime error inside a route:

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/ok': { GET: { body: 1 } },
  '/broken': { GET: { body: 1 / 0 } },
}
```

<!-- liar:run -->
```sh
$ liar routes
GET  /broken
GET  /ok
```

`1 / 0` is computed only when someone requests `/broken`. `GET /ok` keeps answering while
`/broken` alone is a `500`. So `Unknown variable`, and any other parse or static error, takes the
file with it, and almost everything else stays in the one route that hit it.

## `std.trace`: printing from inside a route

`std.trace(message, value)` prints `message` to standard error and evaluates to `value`, so it
wraps what a route returns anyway:

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  '/greet/{name}': {
    GET(req):
      std.trace(
        'greeting requested for ' + req.path.name,
        { body: { greeting: 'Hello, ' + req.path.name } }
      ),
  },
}
```

<!-- liar:serve -->
```sh
$ liar serve -v
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/greet/Alice
{"greeting":"Hello, Alice"}
```

<!-- liar:stop -->

Without `-v`, a trace goes to the server's standard error. With `-v`, it is printed in that
request's log entry, beside its headers and body. Under `liar mcp`, traces go to the `log` tool,
in the entry of the request that caused them.

## `liar eval`: testing one piece without a server

`liar eval` runs one file without a server and prints what it evaluates to. It is the fastest way to
try a helper or a fixture on its own:

<!-- liar:write lib/pricing.jsonnet -->
```jsonnet
{
  totalCents(lines):: std.foldl(function(sum, l) sum + l.priceCents * l.qty, lines, 0),
}
```

<!-- liar:write probe.jsonnet -->
```jsonnet
local pricing = import 'lib/pricing.jsonnet';
pricing.totalCents([{ priceCents: 500, qty: 2 }, { priceCents: 150, qty: 1 }])
```

<!-- liar:run -->
```sh
$ liar eval probe.jsonnet
1150
```

`probe.jsonnet` is scratch: point it at one function with one input, and delete it once the
route works.

A route that reads written data reads it, under `liar eval`, from the file `--store` names, in
the shape [`GET /_liar/store`](../reference/router.md#the-reserved-path-_liar) answers.

## The trap: a shared value remembers its own mistake

A *static* route, a value and not a function, is computed once per VM and reused
([the router reference](../reference/router.md#a-static-route-is-built-once-per-vm)). So is
anything routes share, such as a top-level `local`: every later request on that VM reuses the
result, **an error included.**

<!-- liar:write shared/liar.jsonnet -->
```jsonnet
local product(sku, stock) =
  assert stock >= 0 : 'product %s has negative stock' % sku;
  { sku: sku, stock: stock };

local catalogue = [product('a', 1), product('b', -1)];  // the mistake

{
  '/a': { GET(req): { body: { skus: [p.sku for p in catalogue] } } },
  '/health': { GET: { body: { ok: true } } },
}
```

<!-- liar:serve -->
```sh
$ liar serve shared/liar.jsonnet
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s -o /dev/null -w '%{http_code}\n' localhost:8080/a
500
$ curl -s -o /dev/null -w '%{http_code}\n' localhost:8080/a
500
$ curl -s -o /dev/null -w '%{http_code}\n' localhost:8080/health
200
```

`/a` fails every time, until the file changes: `catalogue`'s error is cached like a value.
`/health` never reads `catalogue`, so it is untouched. Fix the line and save:

<!-- liar:write shared/liar.jsonnet -->
```jsonnet
local product(sku, stock) =
  assert stock >= 0 : 'product %s has negative stock' % sku;
  { sku: sku, stock: stock };

local catalogue = [product('a', 1), product('b', 3)];

{
  '/a': { GET(req): { body: { skus: [p.sku for p in catalogue] } } },
  '/health': { GET: { body: { ok: true } } },
}
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/a
{"skus":["a","b"]}
```

<!-- liar:stop -->

The next request after a save reloads and recomputes, unless `--no-reload` is set.

## `-v`: the whole exchange

`liar serve -v` logs one block per request: the request and response headers and bodies, and any
`std.trace` output. Bodies over 4 KiB are cut, and the log names how many bytes it dropped. A
request body over the 1 MiB limit is shown up to it and marked. Headers are printed verbatim,
`Authorization` included, so keep `-v` to a loopback mock. A request liar answered itself, such as a
`404` or a preflight, still shows the body the client sent.

The block reads like `curl -v` with the arrows turned round: `<` is what liar receives, `>` what it
sends, and `*` is liar's own remark. Bodies print raw, so a body can go straight into `jq`:

```text
* POST /echo 200 1.421ms
< POST /echo HTTP/1.1
< Accept: */*
< Content-Length: 8
< Content-Type: application/json
< Host: 127.0.0.1:8080
< User-Agent: curl/7.88.1
<
{"n":42}
> HTTP/1.1 200 OK
> Content-Type: application/json
>
{"n":42}
```

## Where next

- [The CI guide](ci.md): `--strict`, to make a startup mistake fail loudly.
- [The router reference](../reference/router.md#errors-and-the-liar-marker): what each `Liar`
  value means.
