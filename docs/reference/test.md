# Reference: tests and coverage

What a test in `tests/` holds, and what `--coverage` counts. The command is
[`liar test`](commands.md#liar-test).

## A test

A file of `tests/` holds the cast, a few lines on who and what exists in the API's world, and the
tests. Each test is steps, and each step is a request and the status it must get:

```json
{
  "cast": "Ada holds account1 in euros. Bo opens a dollar account.",
  "tests": [
    {
      "name": "Bo opens an account, then reads it back",
      "steps": [
        { "method": "POST", "path": "/accounts", "headers": { "Authorization": "Bearer bo" },
          "body": { "id": "acc-bo", "owner": "Bo", "currency": "USD" }, "status": 201 },
        { "method": "GET", "path": "/accounts/acc-bo", "status": 200 }
      ]
    },
    {
      "name": "a currency the bank does not hold is refused",
      "assumed": "the bank holds EUR and USD; the spec does not list its currencies",
      "steps": [{ "method": "POST", "path": "/accounts", "headers": { "Authorization": "Bearer bo" },
                  "body": { "id": "acc-yen", "owner": "Bo", "currency": "JPY" }, "status": 422 }]
    }
  ]
}
```

A test passes when every step gets its `status`. Each test starts from the mock's initial store,
and runs in liar's own process: no server is started. `assumed` says what a test takes for
granted that the spec does not say.

`liar import` writes the tests it can make from the spec: `tests/<file>.seed.json` from its paths
and statuses, and `tests/<file>.example.json` from its request examples. Name your own
`tests/<name>.test.json`.

## Coverage of the spec

With `--coverage`, `liar test` lists each element of the spec that no passing test, and no record
in `data/`, shows yet:

| element | shown by |
|---|---|
| an operation | a step routed to it |
| a response | a step answered its status, with a body its schema accepts |
| a request body or a parameter | a step that sends it |
| a security requirement | a step answered `401` or `403` |
| a list's page, sort or filter | a step that sends its parameter, and gets records that show it worked |
| an `enum` value, a `oneOf` alternative, an optional field | a record in `data/`, or a body a step sends |
| a callback or a webhook | a step whose answer sends it |

The spec is the one the router's header names. `--spec` names another, a file or a URL:
`liar test --coverage --spec https://api.example.com/openapi.yaml` lists what a newer version
added.
