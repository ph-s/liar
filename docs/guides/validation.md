# Guide: validating requests

A mock usually only has to *return* something. This guide is for the other half: judging what a
client sent. Two things can be wrong with a request, and each needs its own tool.

<!-- liar:root /home/you/shop -->

## The client's mistake: a schema

A JSON Schema describes the shape a request body must have: required fields, types, extra
fields not allowed. `schema.validate(schema, instance)`, from
[`liar/schema.libsonnet`](../reference/builtins.md#liarschemalibsonnet), returns every violation,
and `[]` when there is none. Here it guards an order:

<!-- liar:write schema.json -->
```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["sku", "qty"],
  "properties": {
    "sku": { "type": "string" },
    "qty": { "type": "integer", "minimum": 1 }
  }
}
```

<!-- liar:write liar.jsonnet -->
```jsonnet
local errors = import 'liar/errors.libsonnet';
local schema = import 'liar/schema.libsonnet';
local order = import 'schema.json';

// What this shop sells. A schema cannot know this list, so a business rule
// below compares the order against it.
local catalogue = [
  { sku: 'SKU-1', stock: 4 },
  { sku: 'SKU-2', stock: 2 },
];

{
  '/orders': {
    POST(req):
      local body = req.body;
      local violations = schema.validate(order, body);
      if violations != [] then
        errors.badRequest400('the order does not match the schema', { violations: violations })
      else
        local hit = std.filter(function(p) p.sku == body.sku, catalogue);
        if hit == [] then errors.badRequest400('%s is not in the catalogue' % body.sku)
        else if body.qty > hit[0].stock then
          errors.badRequest400('only %d of %s in stock' % [hit[0].stock, body.sku])
        else { status: 201, body: { accepted: true } },
  },
}
```

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

A body missing a required field never reaches the business rule: the schema catches it first,
and names what is wrong:

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"qty": 2}' localhost:8080/orders
{"detail":"the order does not match the schema","status":400,"title":"Bad Request","type":"about:blank","violations":["$: required: missing properties: [\"sku\"]"]}
status 400
```

## The client's mistake a schema cannot express

`{"sku": "SKU-1", "qty": 99}` matches the schema, but the shop does not have 99 of `SKU-1`. That
rule needs the catalogue, so it is plain Jsonnet, run once the shape is right:

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"sku":"SKU-1","qty":99}' localhost:8080/orders
{"detail":"only 4 of SKU-1 in stock","status":400,"title":"Bad Request","type":"about:blank"}
status 400
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"sku":"SKU-1","qty":2}' localhost:8080/orders
{"accepted":true}
status 201
```

<!-- liar:stop -->

`examples/validate/` works this further: a stock check and a client-computed total, both held to
the catalogue the `/products` route serves.

## The component's mistake, in a test: `http.reject`

In a component test, the mock is the double for an API the component calls, and a request that
breaks the contract is a bug in the component. A `400` is the wrong answer: the component handles
it, and the test passes with the bug in place. `http.reject`, from `liar/http.libsonnet`, fails the
request instead. liar answers `500` with Jsonnet's error and marks it `rejected`, not
`config-error`: the request is at fault, not the file. Write it as the message of an `assert`,
which is read only when the check fails:

<!-- liar:write double/liar.jsonnet -->
```jsonnet
local http = import 'liar/http.libsonnet';
local schema = import 'liar/schema.libsonnet';
local order = import '../schema.json';

{
  '/orders': {
    POST(req):
      local violations = schema.validate(order, req.body);
      assert violations == [] : http.reject('body: ' + std.join('; ', violations));
      { status: 201, body: { accepted: true } },
  },
}
```

<!-- liar:serve -->
```sh
$ liar serve double/liar.jsonnet
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s -i -X POST -H 'Content-Type: application/json' -d '{"qty": 2}' localhost:8080/orders | grep -iE '^(HTTP|Liar)'
HTTP/1.1 500 Internal Server Error
Liar: rejected
$ curl -s -X POST -H 'Content-Type: application/json' -d '{"qty": 2}' localhost:8080/orders | head -1
RUNTIME ERROR: body: $: required: missing properties: ["sku"]
```

<!-- liar:stop -->

`liar serve -v` and the MCP `log` tool show the same marker and body. Under `--strict`, the first
rejection ends `liar serve` with exit status 5, so a CI job fails even if the component handled the
`500` quietly. A broken mock exits 3 instead. `examples/component-test/` is a page and the double
it calls.

→ [Debugging](debugging.md) covers reading a longer trace.
