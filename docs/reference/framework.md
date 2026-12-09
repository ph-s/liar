# Reference: the framework's layout

The framework is a fixed set of folders for a mock that has outgrown one file. Each folder holds
one kind of thing, so whoever opens the mock knows where to look. `liar import` writes it, and a
mock written without a spec, by your agent or by hand, can follow it too. It is a convention of
plain files: `liar serve` does not depend on it.

<!-- liar:root /home/you/todos -->
<!-- liar:after ../from-a-spec.md -->

## The layout

An import writes these folders. The mock [From an OpenAPI spec](../from-a-spec.md) imports is
used below.

| path | holds | written by |
|---|---|---|
| `liar.jsonnet` | the route files added together, and the checks of `data/` | the import |
| `routes/` | what each operation answers: its statuses, its request body schema, and where its body comes from; a write that keeps records has `compute` and `refuse` for the logic the spec states in prose. One file per tag | the import, then edited for behaviour the spec cannot say, where a `TODO(liar):` comment marks it |
| `data/` | the records, one JSON array per model: `data/Product.json`. A list answers them, and a lookup by path parameter finds one | the import starts it from the spec's examples; an agent writes the records a test needs |
| `model/` | what a record looks like: a value for every field, and `new(fields)`, which merges a record's fields over them | the import, then edited to change every record at once |
| `schema/` | each model as JSON Schema, which a request body is checked against | the import; it follows the spec |
| `lib/` | only what is about this one spec: `lib/check.libsonnet`, what `data/` is checked against; `lib/errors.jsonnet` when the spec's errors share one shape; `lib/schemas.libsonnet` and `lib/bundles.json` when a schema refers to another; `lib/authorize.libsonnet` when an operation requires a security scheme; `lib/webhooks.libsonnet` when the spec has webhooks | the import |
| `tests/` | requests and the status each must get, which [`liar test`](commands.md#liar-test) runs. `.seed.json` comes from the spec's paths and statuses, `.example.json` from its request examples, and `.test.json` is your own ([tests and coverage](test.md)) | the import writes the seed and example tests; an agent writes the `.test.json` files |
| `spec/` | a copy of a spec fetched from a URL, which the header of `liar.jsonnet` names and `liar test --coverage` reads again. A spec given as a file stays where it is | the import |

Where each part comes from, and how `liar test` runs one test:

```text
the spec has            liar import writes                you write
------------            ------------------                ---------
schemas            -->  schema/  model/
response examples  -->  data/                             data/: the records a test needs
paths, operations  -->  routes/  lib/  liar.jsonnet       routes/: at each TODO(liar)
paths, statuses    -->  tests/*.seed.json                 tests/*.test.json
request examples   -->  tests/*.example.json


one test, as liar test runs it:

  data/ ---------> store
                     |
                     v
  a step --------> routes/ --------> answer: is its status the one the step names?
                   ^     ^
              schema/   model/
```

## Checking the records

`lib/check.libsonnet` is the router's hidden [`checks::`](router.md#checks-what-the-data-is-checked-against)
field. Each time the mock loads, and whenever `liar check` runs, it checks each record in `data/`:

- that the file is an array of objects;
- each record, as a route serves it, against its model's schema, `format` included for
  `date-time`, `date`, `uuid` and `email`, so a `shipDate` of `"next week"` is reported;
- each field a record names that its schema does not declare, in nested records, in inline
  objects, and in a `oneOf` or `anyOf` model, where a field no alternative declares is reported;
- two records with the same lookup key, of which a lookup only finds the first;
- a field that names a record where no record in that model's `data/` file has that key: `petId`
  on an `Order` names a `Pet`'s `id`, each element of `tagIds` a `Tag`'s, and `parentId` on a
  `Category` another `Category`.

A misspelt field is the problem this catches that nothing else does. Every field a record leaves
out gets its model's value, so `"titel"` is not an error anywhere else:

<!-- liar:write data/Todo.json -->
```json
[
  { "id": 1, "title": "Write the router" },
  { "id": 2, "titel": "Write the tests", "done": "no" }
]
```

<!-- liar:run -->
```sh
$ liar check; echo $?
liar: warning: data/Todo.json[1].done: type: no has type "string", want "boolean"
liar: warning: data/Todo.json[1].titel: not a field of Todo
3
```

`serve` and `mcp` print the same lines each time they load the mock, and keep serving.

## Without a spec

A mock your agent writes without a spec can use the same folders, and so can one you write by
hand. [Structuring a mock](../structuring.md) grows a hand-written router into `routes/`, `data/`
and `lib/`.
