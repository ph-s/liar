# Guide: finishing an imported mock

`liar import` writes a mock that answers every operation of the spec, but it is not finished. A
spec says what a request and its answer look like. It does not say what the server decides, which
records your tests start from, or the rules it gives only in words. Your coding agent finishes the
mock, and you review its diff.

This guide carries on in the folder that [From an OpenAPI spec](../from-a-spec.md) left.

<!-- liar:root /home/you/todos -->
<!-- liar:after ../from-a-spec.md -->

## With the plugin

In Claude Code or Codex, the plugin's `import` skill runs `liar import` and then finishes the mock
in the same session ([Write a mock from a spec](../with-the-plugin.md#write-a-mock-from-a-spec)).
Run it in place of `liar import`:

```text
/liar:import todos.yaml
```

## With another agent

1. Commit what `liar import` wrote. The diff then shows the agent's edits apart from the import.
2. Connect `liar mcp` ([With a coding agent](../with-an-agent.md#connect-liar-mcp)). The agent then
   serves the mock and sends it requests while it works.
3. Ask the agent to finish the mock. For example:

> Use liar to finish the mock that liar import wrote in this folder, from todos.yaml. Resolve each
> TODO(liar) mark. Apply every rule the spec gives only in words. Write the records a test needs in
> data/. Write tests until liar test --coverage lists nothing open.

Add what the spec does not say: the errors your code must handle, and the data your tests need.

## What the agent works from

- **The `TODO(liar)` marks.** Each one is a place where the spec left something to the server,
  with an instruction that says what to write. `liar import` counts them in its report, and
  `grep -rn 'TODO(liar)' .` lists them.
- **The spec's descriptions.** A rule such as "a new todo is not done" is in a description, not
  in a schema.
- **`liar test --coverage`**, which lists each part of the spec that no test or record shows yet.
- **`liar check`**, which reports a record that breaks its schema and a misspelt field.
- **The `log` tool** of `liar mcp`, which holds each request the mock answered, and its answer.

## What the agent edits

| file | what it holds |
|---|---|
| `data/Todo.json` | the records that exist when the mock starts. A record names only the fields that matter; the model fills in the others from a fixed seed |
| `model/Todo.libsonnet` | what a record looks like. Every record and every write goes through its `new` |
| `routes/todos.jsonnet` | what each operation answers, and the steps of each write |
| `tests/` | the requests a test sends, and the answers it expects |

[The framework's layout](../reference/framework.md) says what every folder holds.

### Logic of your own

Each write that keeps what it writes has two steps at the top of its handler:

- `compute(rec)` returns the record to store, so a field the server works out is set there;
- `refuse(rec)` returns a status the spec declares, which then answers the request and writes
  nothing, or `null` to accept it.

Both start as doing nothing. For example, to start a new todo undone and to refuse a title that is
taken with the spec's `422`, the agent writes this in `addTodo` in `routes/todos.jsonnet`:

```jsonnet
local compute(rec) = rec { done: false };
local refuse(rec) =
  if std.member([t.title for t in store.rows('Todo')], std.get(rec, 'title')) then '422' else null;
```

A body that breaks the schema gets the spec's status for that, and its violations go to
`std.trace`, so `liar serve -v` and the `log` tool show them.

## Review what it wrote

Read the diff as you would any change. Then try the mock:

- `liar check` reports a record that breaks its schema.
- `liar test` runs the tests in `tests/`.
- `liar test --coverage` lists what no test shows.
- `liar serve` serves the mock to `curl` or to your app. A `Prefer: code=404` header asks for a
  status the spec declares.

## Import again

`liar import` never overwrites a file, so running it again cannot undo an edit:

<!-- liar:run -->
```sh
$ liar import todos.yaml
liar import: nothing was written; these files already exist:
  data/Todo.json
  liar.jsonnet
  lib/check.libsonnet
  model/Todo.libsonnet
  routes/todos.jsonnet
  schema/Todo.json
  tests/todos.seed.json
liar import: to replace them with the files from this spec, run liar import again with --overwrite
```

When the spec changes, give the new version to the agent. In Claude Code or Codex, the plugin's
`update` skill takes it in ([Keep it up to date](../with-the-plugin.md#keep-it-up-to-date)). With
another agent, ask it to do the same steps:

1. Import the old version and the new one into two scratch folders. The same spec always imports
   to the same files.
2. Apply `diff -ruN` of the two folders to the mock with GNU `patch --merge`.
3. Resolve the conflicts that `patch` marks.
4. Run `liar check` and `liar test`.

`liar test --coverage --spec` with the new version, or its URL, lists what the new version added.

A few things in a spec are not imported, such as a path liar's router cannot match or a `$ref`
to another file. [Current limits](../limits.md#liar-import-leaves-out-what-the-router-cannot-match)
lists them.
