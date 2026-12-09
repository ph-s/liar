# From an OpenAPI spec

`liar import` reads an OpenAPI spec and writes a mock that serves every operation in it. A create
adds a record that the next read sees. The import is where a mock starts, not where it ends: your
coding agent finishes it ([Finishing an imported mock](guides/openapi.md)).

<!-- liar:root /home/you/todos -->

## Import

<!-- liar:write todos.yaml -->
```yaml
openapi: 3.1.0
info: { title: Todos, version: "1" }
paths:
  /todos:
    get:
      operationId: listTodos
      parameters:
        - { name: done, in: query, schema: { type: boolean } }
        - { name: sort, in: query, schema: { type: string, enum: [title, -title] } }
      responses:
        "200":
          description: the todos
          content:
            application/json:
              schema:
                type: array
                items: { $ref: "#/components/schemas/Todo" }
    post:
      operationId: addTodo
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/Todo" }
      responses:
        "201":
          description: created
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Todo" }
        "422":
          description: not a todo
  /todos/{todoId}:
    get:
      operationId: getTodo
      responses:
        "200":
          description: one todo
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Todo" }
        "404":
          description: no such todo
components:
  schemas:
    Todo:
      type: object
      required: [title]
      properties:
        id: { type: integer, examples: [1] }
        title: { type: string, examples: [Write the router] }
        done: { type: boolean }
```

<!-- liar:run -->
```sh
$ liar import todos.yaml
data/Todo.json
liar.jsonnet
lib/check.libsonnet
model/Todo.libsonnet
routes/todos.jsonnet
schema/Todo.json
liar import: stateful Todo at /todos and /todos/{todoId}, keyed by id (a create without one takes the next integer), from data/Todo.json: GET /todos lists (sorts by sort, ties in ascending id, liar's choice); POST /todos creates; GET /todos/{todoId} reads
liar import: 1 TODO(liar) mark; to list it, run grep -rn 'TODO(liar)' .
liar import: a commit now keeps your edits apart in a diff; if this folder is in git, commit these files before you edit them
tests/todos.seed.json
liar import: coverage: 9 of 14 spec elements shown by a test or a record; liar test --coverage lists what is open
$ liar routes
GET   /todos/{todoId}
GET   /todos
POST  /todos
```

Each line that names a file is a file it wrote. The other lines are its report, which you can read
in this order:

- **stateful**: which resources remember a write, so that a create is in the next list;
- **TODO(liar)**: how many places the spec left something for you to write, each marked with a
  `TODO(liar):` comment in the files;
- **a commit now**: commit before you edit, so your edits show in a diff;
- **coverage**: how much of the spec the tests in `tests/` already show. `liar test --coverage`
  lists the rest.

[The report](reference/import.md#the-report) explains every kind of line. Most edits go in three
files:

- `data/Todo.json` holds the todos that exist;
- `model/Todo.libsonnet` says what a todo looks like;
- `routes/todos.jsonnet` says what each operation answers.

[The framework's layout](reference/framework.md) says what every folder holds.

## Serve it

<!-- liar:serve -->
```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

In a second terminal, list the todos, create one, and list them again:

<!-- liar:run -->
```sh
$ curl -s localhost:8080/todos
[{"done":false,"id":1,"title":"Write the router"}]
$ curl -s -w '\nstatus %{http_code}\n' -X POST -H 'Content-Type: application/json' -d '{"title":"Ship it"}' localhost:8080/todos
{"done":false,"id":2,"title":"Ship it"}
status 201
$ curl -s localhost:8080/todos
[{"done":false,"id":1,"title":"Write the router"},{"done":false,"id":2,"title":"Ship it"}]
```

<!-- liar:stop -->

The new todo lives in memory: a restart starts over from `data/Todo.json`.

## Where next

[Finishing an imported mock](guides/openapi.md) carries on in the same folder: your agent writes
what the spec leaves out, the records a test needs and the logic of your own, and you review it.
[The import's rules](reference/import.md) has the rules `liar import` follows.
