# Getting started

Write a mock in one file, serve it, and change it while it runs. You need `liar`, `curl` and a
text editor. Here you write the mock by hand to see how one works. In your project, your coding
agent writes it ([With a coding agent](with-an-agent.md)).

<!-- liar:root /home/you/hello -->

A line that starts with `$` is a command to type, and the lines under it are what you should see.

## A mock is a file of routes

In an empty folder, create `liar.json`:

<!-- liar:write liar.json -->
```json
{
  "/health": {
    "GET": { "body": { "ok": true } }
  },
  "/users": {
    "GET": {
      "body": [
        { "id": 1, "name": "Alice" },
        { "id": 2, "name": "Bob" }
      ]
    }
  }
}
```

Each key is a path. Under it, each key is an HTTP method, and its value is the answer. Here the
answer is only a `body`, which liar sends as JSON with the status `200`.

`liar routes` reads the file and lists what it serves:

<!-- liar:run -->
```sh
$ liar routes
GET  /health
GET  /users
```

## Serve it

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

`liar serve` finds `liar.json` in the folder by itself. Leave it running, and in a second
terminal:

<!-- liar:run -->
```sh
$ curl -s localhost:8080/users
[{"id":1,"name":"Alice"},{"id":2,"name":"Bob"}]
```

## Change it while it runs

Change `"Bob"` to `"Bea"` in `liar.json`, save, and ask again:

<!-- liar:write liar.json -->
```json
{
  "/health": {
    "GET": { "body": { "ok": true } }
  },
  "/users": {
    "GET": {
      "body": [
        { "id": 1, "name": "Alice" },
        { "id": 2, "name": "Bea" }
      ]
    }
  }
}
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/users
[{"id":1,"name":"Alice"},{"id":2,"name":"Bea"}]
```

There is no restart: liar reads the file again when it changes. If the file has an error, the
server keeps running and answers with that error until you fix it.

## Answer from the request

So far each answer is fixed. To answer from the request, a route needs code, and the file becomes
Jsonnet: JSON with variables, functions and imports. Every JSON file is already valid Jsonnet, so
nothing you wrote changes. Stop `liar serve` with Ctrl-C, and rename the file:

<!-- liar:stop -->

<!-- liar:run -->
```sh
$ mv liar.json liar.jsonnet
```

Add one route at the end of `liar.jsonnet`:

<!-- liar:write liar.jsonnet -->
```jsonnet
{
  "/health": {
    "GET": { "body": { "ok": true } }
  },
  "/users": {
    "GET": {
      "body": [
        { "id": 1, "name": "Alice" },
        { "id": 2, "name": "Bea" }
      ]
    }
  },
  "/hello/{name}": {
    GET(req): { body: { hello: req.path.name } },
  },
}
```

`{name}` in the path matches any one segment of the URL. `GET(req)` is a function: liar calls it
with each request, `req`, and serves what it returns. `req.path.name` is the segment that
matched. The new route is written in Jsonnet's own style, with no quotes around keys, but the
JSON above it works as it is.

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

<!-- liar:run -->
```sh
$ curl -s localhost:8080/hello/world
{"hello":"world"}
```

<!-- liar:stop -->

That is the whole idea: a route is either a fixed answer or a function of the request.

## Where next

- [The request and the answer](request-and-answer.md): what `req` holds, and what a route can
  answer besides a body.
- `liar init` lists working examples to copy, larger than this one; [Examples](examples.md)
  describes each.
