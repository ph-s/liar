# Guide: remembering what a client writes

A mock that answers `POST /tasks` with `201` and then lists the same tasks as before makes correct
client code look broken. liar remembers what a client writes, in memory, while it runs. Nothing
is written to disk, and a restart puts the data back to where the liar file starts it.

<!-- liar:root /home/you/board -->

Three things make that work:

- **`store::` is where the data starts.** A hidden field of the router object (two colons, so it
  is not a route): collections, each an object mapping a record's key to the record.
- **`req.store` is what a route reads.** The data as it stood when the request arrived.
- **`store` in an envelope is what a route writes.** The collections and keys it changes. liar
  applies them only if the whole response renders. It applies a `store` at any status, so a route
  that refuses a request leaves `store` out.

A route never changes anything itself: it *returns* the change.

## CRUD in one line each

`liar/api.libsonnet` has the write routes most mocks want. `list` and `one` read a stored
collection, and `create`, `replace`, `patch` and `remove` write it. Each owns one method, so they
compose with `+`:

<!-- liar:write data/tasks.json -->
```json
[
  { "id": 1, "title": "Write the router", "status": "done" },
  { "id": 2, "title": "Point the front end at the mock", "status": "open" }
]
```

<!-- liar:write liar.jsonnet -->
```jsonnet
local api = import 'liar/api.libsonnet';

local tasks = api.stored('tasks');

{
  store:: { tasks: api.index(import 'data/tasks.json', 'id') },

  '/tasks': api.list(tasks, 'status') + api.create(tasks),
  '/tasks/{id}': api.one(tasks) + api.replace(tasks) + api.patch(tasks) + api.remove(tasks),
}
```

`api.stored('tasks')` names the collection the helpers read and write. `api.index` makes the
collection's start from the array in `data/tasks.json`: an object that holds each row under its
`id`.

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"title":"Ship it"}' localhost:8080/tasks
{"id":3,"title":"Ship it"}
status 201
$ curl -s localhost:8080/tasks/3
{"id":3,"title":"Ship it"}
$ curl -s -X PATCH -H 'Content-Type: application/json' -d '{"status":"open"}' localhost:8080/tasks/3
{"id":3,"status":"open","title":"Ship it"}
$ curl -s 'localhost:8080/tasks?status=open&limit=1'
{"items":[{"id":2,"status":"open","title":"Point the front end at the mock"}],"limit":1,"offset":0,"total":2}
$ curl -s -o /dev/null -w 'status %{http_code}\n' -X DELETE localhost:8080/tasks/3
status 204
$ curl -s -w '\nstatus %{http_code}\n' localhost:8080/tasks/3
{"detail":"not found","id":"3","status":404,"title":"Not Found","type":"about:blank"}
status 404
```

[The built-ins reference](../reference/builtins.md#what-the-four-writes-answer) has what each
answers. The key is `id`, and `api.stored('tasks', key='uuid')` names another. To reshape a body
before it is stored, pass `transform=function(req, body) ...` to `create`, `replace` or `patch`.

`api.list` always pages. If your API's list is a bare array, write the `GET` yourself and keep
the helpers for the rest: `'/tasks': { GET(req): { body: store.rows('tasks') } } + api.create(tasks)`,
with `store` from `liar/store.libsonnet`.

## Any other write is a route that returns `store`

The `api` helpers are a shortcut, not a limit. Any route may answer `store` beside `status` and
`body`: `{ collection: { key: record } }`, where a `null` record deletes the key. One answer's
writes apply together or not at all, so a route can move a value between collections safely.

<!-- liar:write liar.jsonnet -->
```jsonnet
local errors = import 'liar/errors.libsonnet';
local store = import 'liar/store.libsonnet';

{
  store:: {
    stock: { widget: { qty: 1 } },
    orders: {},
  },

  '/orders': {
    POST(req):
      local item = req.body.item;
      if !(item in req.store.stock) then errors.unprocessableContent422('unknown item')
      else if req.store.stock[item].qty < 1 then errors.conflict409('out of stock')
      else
        local order = req.body + { id: store.nextId('orders'), status: 'pending' };
        {
          status: 201,
          body: order,
          store: {
            orders: { [std.toString(order.id)]: order },
            stock: { [item]: { qty: req.store.stock[item].qty - 1 } },
          },
        },
    GET: { body: [] },
  },
}
```

<!-- liar:run -->
```sh
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"item":"widget"}' localhost:8080/orders
{"id":1,"item":"widget","status":"pending"}
status 201
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"item":"widget"}' localhost:8080/orders
{"detail":"out of stock","status":409,"title":"Conflict","type":"about:blank"}
status 409
```

<!-- liar:stop -->

Other writes follow the same pattern:

- a batch is many keys in one `store`;
- an action such as `POST /orders/{id}/cancel` reads the record and writes it back changed;
- a singleton such as `PUT /settings` is a collection with one fixed key;
- a conditional write compares `If-Match` with a field and answers `412` without a `store`;
- a `GET` that counts its calls writes back a counter record.

[`examples/crud/`](https://github.com/ph-s/liar/blob/main/examples/crud/liar.jsonnet) has a task board with a validated `POST` and
an action route.

## Reading and resetting the data

liar answers [`/_liar/store`](../reference/router.md#the-reserved-path-_liar) itself. `GET` is
the data now, and `DELETE` puts it back to `store::`, as a restart does, `req.count` and next ids
included. `curl localhost:8080/_liar/store` reads it, and
`curl -X DELETE localhost:8080/_liar/store` resets it. Under `liar mcp`, the `store` tool does
both.

A route of your own can also reset or dump, under a path your API already has:

```jsonnet
'/_reset': { POST(req): { status: 204, body: null, store: store.resetTo(req.store, $.store) } },
'/_dump': { GET(req): { body: req.store } },
```

`store.resetTo(req.store, $.store)`, from `liar/store.libsonnet`, puts every collection back to
its start. It is an ordinary write, so the ids it deletes stay counted: `store.nextId` does not
hand them out again. `req.store` is hidden, so a route that echoes `req` does not hand out the
data.

A route that reads the data must be a function, `GET(req):`. A value such as
`GET: { body: store.rows('tasks') }` is built once and kept, so liar answers it with a `500` that
says so ([a static route is built once per VM](../reference/router.md#a-static-route-is-built-once-per-vm)).

## What a restart, an edit and a race do

- **A restart** puts the data back to `store::`. Nothing is kept.
- **An edit to the liar file** keeps the data, unless it changed `store::`. Then the data resets
  to the new start, and liar says so on stderr. A `store::` that fails to evaluate does not stop
  the server: routes that read `req.store` answer `500`, the rest keep working, and restoring it
  keeps the data.
- **Concurrent requests** each read one consistent version, and a write applies only if nothing
  else wrote since. A request that lost runs again against what won, so two creates never get the
  same id. A route may run more than once for one request, which is harmless: it only returns its
  write.

## Writes into a collection nobody declared

A write to a collection `store::` does not declare is a `500` that names it and lists the ones
that exist, so a typo does not create a collection no read finds. Declare it, empty, in
`store::`.

## Limits

What a write cannot do, such as store a `null` record or nest a collection in another, is in
[current limits](../limits.md#written-data-is-in-memory-and-one-level-deep).
