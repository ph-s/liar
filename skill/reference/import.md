# Reference: taking an imported spec to full coverage

`liar import <spec>` writes a mock that serves every operation. It cannot know what the spec says
only in words, and it cannot invent test data that fits together. This page is the order to work
in until `liar test --coverage` exits `0`: every test passes, and every element of the spec is
shown by a test or a record.

If you have a URL and not a file, run `liar import <url>`. It fetches the spec and keeps a copy in
`spec/`, where `liar test --coverage` reads it again. If the fetch fails with `401` or `403`,
the spec is behind a login. liar sends no credentials, so ask the user for the file.

<!-- liar:root /home/you/bank -->

<!-- liar:write openapi.yaml -->
```yaml
openapi: 3.1.0
info: { title: Bank, version: "1" }
paths:
  /accounts:
    get:
      responses:
        "200":
          description: every account
          content:
            application/json:
              schema: { type: array, items: { $ref: "#/components/schemas/Account" } }
    post:
      requestBody:
        content:
          application/json:
            schema: { $ref: "#/components/schemas/Account" }
      responses:
        "201":
          description: opened
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Account" }
        "400": { description: The body breaks its schema. }
        "422": { description: The bank does not hold that currency. }
  /accounts/{id}:
    parameters: [{ name: id, in: path, required: true, schema: { type: string } }]
    get:
      responses:
        "200":
          description: one account
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Account" }
        "404": { description: no such account }
components:
  schemas:
    Account:
      type: object
      required: [id, owner, currency]
      properties:
        id: { type: string }
        owner: { type: string }
        currency: { type: string }
        kind: { type: string, enum: [checking, savings] }
```

## 1. Import, and read what it says

<!-- liar:run -->
```sh
$ liar import openapi.yaml 2>&1 | tail -n 4
liar import: 2 TODO(liar) marks; to list them, run grep -rn 'TODO(liar)' .
liar import: a commit now keeps your edits apart in a diff; if this folder is in git, commit these files before you edit them
tests/accounts.seed.json
liar import: coverage: 11 of 14 spec elements shown by a test or a record; liar test --coverage lists what is open
```

The report above that line says which resources keep what clients write. Read every `stateless`
line before you edit anything. `liar import` cannot run again over your edits, so now is the
cheapest time to fix a misread spec. If a reason names a field or a key, fix it in the spec:

- `{p} names no field of X`: put `x-liar-key: <field>` on the item path. It names the field that
  the parameter matches.
- A resource whose evidence lacks only a list: put `x-liar-resource: <name>` on its path.
- A path that should keep nothing: put `x-liar-resource: false` on it.
- A field that names another model's record by a name the import does not read, such as `owner`
  holding a `User`'s `username`: put `x-liar-ref: User.username` on the field.

Then run `liar import` again into an empty folder. For any other reason, such as an action whose
effect the spec does not say, write code in the route with `liar/store.libsonnet`.

## 2. List what is open

<!-- liar:run -->
```sh
$ liar test --coverage; echo "exit $?"
open response POST /accounts 422: a request it answers 422 without Prefer: code=; the spec says: The bank does not hold that currency.; routes/accounts.jsonnet (spec line 24)
open variation Account kind=checking: a record of Account whose kind is checking; data/Account.json (spec line 44)
open variation Account kind=savings: a record of Account whose kind is savings; data/Account.json (spec line 44)
tests: 5 of 5 passed
coverage: 11 of 14 spec elements shown by a test or a record
exit 3
```

Each `open` line is one element: what shows it, and the file to write it in. The `tests:` line
counts the tests that passed. Over MCP the `test` tool with `coverage` set to `true` answers the
same, and `done` is the exit `0`.

## 3. Write the cast, then the records

Before you write a record, decide who and what exists in this API's world. Use the spec's
descriptions and examples: who the customers are, what each owns, one record in each state that an
`enum` names. Write this in a few sentences as the `cast` of `tests/accounts.test.json`, so the
next agent reads the same world. A file that ends in `.test.json` holds your tests. `liar import`
writes only `.seed.json` and `.example.json` files. Then write the records from it into `data/`.
Write a record that others refer to before them. Give each record only the fields that matter. Unless the schema requires a
format, give keys you can read: `acc-ada`, not a drawn uuid.

<!-- liar:write data/Account.json -->
```json
[
  { "id": "acc-ada", "owner": "Ada", "currency": "EUR", "kind": "checking" },
  { "id": "acc-bo", "owner": "Bo", "currency": "USD", "kind": "savings" },
  { "id": "acc-cy", "owner": "Cy", "currency": "EUR" }
]
```

After each edit to `data/`, run `liar check`. It warns when a record breaks its schema, names a
field the schema does not declare, or refers to a record that is not there. Nothing else warns of
these.

## 4. Write the code the spec states in words

A response that the mock never chooses itself has a `// TODO(liar):` mark where its code goes.
Most often, this is a write's `refuse` step. Write the code there. Read only what the spec and the
request give:

<!-- liar:run -->
```sh
$ grep -rn 'TODO(liar)' routes
routes/accounts.jsonnet:34:      // TODO(liar): when the bank does not hold that currency, return '422'.
```

```jsonnet
      // The bank holds euros and dollars.
      local refuse(rec) =
        if !std.member(['EUR', 'USD'], std.get(rec, 'currency', '')) then '422' else null;
```

After you write the code under a mark, replace the mark with one comment. In that comment, say
what you decided where the spec says nothing, as the comment above does. If you decided nothing,
delete the mark. When `data/` holds the records that your tests need, delete the mark in
`liar.jsonnet`. Removing a mark covers nothing by itself. Only a passing test does.

## 5. Write a test for each open element

A test is a request, or several in order, and the status each must get, taken from the cast. If
a test needs something that the spec does not say, such as a list of currencies or a rule for a
conflict, give it `assumed`, saying what. The count names how many tests do, so a reader knows how
much rests on a guess.

```json
{
  "cast": "Ada and Cy hold euro accounts, Bo a dollar savings account. Di opens one.",
  "tests": [
    { "name": "Di opens an account, then reads it back", "steps": [
      { "method": "POST", "path": "/accounts", "body": { "id": "acc-di", "owner": "Di", "currency": "EUR" }, "status": 201 },
      { "method": "GET", "path": "/accounts/acc-di", "status": 200 }
    ] },
    { "name": "a currency the bank does not hold is refused",
      "assumed": "the bank holds EUR and USD; the spec does not list them",
      "steps": [{ "method": "POST", "path": "/accounts", "body": { "id": "acc-yen", "owner": "Di", "currency": "JPY" }, "status": 422 }] }
  ]
}
```

Put these in `tests/accounts.test.json`, beside the tests that `liar import` wrote. Those passed
against the mock as it was imported, from its `data/` records. A `.example.json` test sends a request
example from the spec. A record you replaced or a refusal you wrote can make some of
them fail. If one fails, give it a key that the cast has and a body that your code accepts. If a
test of yours already covers it, delete it. A step's `path` is what a client sends, with the
spec's base path and query. Use `Prefer: code=` only where the open line says that
`Prefer: code=` shows it: a `5xx`, `401`, `403` or `429` that the spec names without a condition a
request can meet. Elsewhere it shows only that the status exists, not that the mock reaches it, so
it does not count.

## 6. Loop until it exits 0

After each edit to `tests/`, `data/` or a route, run `liar test --coverage`. Fix the first kind of line
it prints before the next kind:

- `test "...", step n (...): answered 400, not 201: ...`: the test's request is wrong more often
  than the mock is. Read the body; a `400` names the field.
- `open response ...`: write the code that answers it. Then write the test.
- `open variation ...`, `open relation ...`: a record in `data/`. `<field> left out` asks for a
  record without that optional field. When you fill in the other records, keep one such record.
- `open response ...` that says `Prefer: code=` shows it: a test that sends that header. Do not
  invent a header or a value that makes the mock answer it on its own: no client sends it.
- `open parameter ...`: a test that sends the parameter.
- `open list ...`: records the parameter changes the answer for, and a test that sends it. A filter
  counts where every record answered holds the value, a sort where two records or more come in
  its order, a page where it is not empty and no longer than the size asked for.
- `open security ...`: a test without the credential, answered `401` or `403`, and the code that
  refuses it.
- `open callback ...`: a test whose request names a URL the callback goes to, such as
  `http://127.0.0.1:9/hooks`; it counts once the route asks for it, whether or not anything
  answers.
- `unserved ...`: liar cannot serve it. Say so in your summary; it is not counted.

When it exits `0`, say in your summary how many tests are `assumed`, and what each assumed.

## 7. Take in a new version of the spec

Do this step only when the spec changes. `liar import --overwrite` replaces your edits. To keep
them, apply only what the spec changed. That is the difference between an import of the old
version and an import of the new one. liar does not do this for you yet, so use `diff` and GNU
`patch`. Before you start, run `patch --version`. If it is not GNU `patch`, ask the person to
install it.

Work in the mock's folder, in this order:

1. If the folder is in git, commit the mock. If you may not commit, ask the person to. If the
   folder is not in git, copy it to another place. You need this to undo the update.
2. Make sure that there is no `update` folder.
3. Put the old spec in `update/old` and the new one in `update/new`. Give both the file name that
   `liar.jsonnet` names, without its folder. If the new version already replaced the old one, run
   `git show <commit>:./openapi.yaml > update/old/openapi.yaml`.
4. If the first import was from a URL, use the copy it kept as the old spec. Download the new
   spec to a file. Do not import either from its URL.
5. Copy each `x-liar-` key that you added to the old spec into the new one. Without them, the
   patch undoes what they did.
6. Import both, with the flags of the first import, such as `--stateless`.

Here the new version gives an account a nickname:

<!-- liar:run -->
```sh
$ mkdir -p update/old update/new
$ cp openapi.yaml update/old/openapi.yaml
$ sed 's/^        kind: .*/&\n        nickname: { type: string }/' openapi.yaml > update/new/openapi.yaml
$ liar import update/old/openapi.yaml update/old 2>&1 | tail -n 1
liar import: coverage: 11 of 14 spec elements shown by a test or a record; liar test --coverage lists what is open
$ liar import update/new/openapi.yaml update/new 2>&1 | tail -n 1
liar import: coverage: 12 of 15 spec elements shown by a test or a record; liar test --coverage lists what is open
```

**If either import does not end with its coverage line, stop.** A patch made after a failed import
of the new version deletes the mock's files. If both do, apply the difference. Leave the spec out
of the patch, and copy the new version over the old one, wherever it is:

<!-- liar:run -->
```sh
$ diff -ruN -x openapi.yaml update/old update/new > update/spec.patch
$ patch --merge --force --no-backup-if-mismatch -p2 < update/spec.patch
patching file lib/check.libsonnet
patching file model/Account.libsonnet
patching file schema/Account.json
$ cp update/new/openapi.yaml openapi.yaml
$ grep -rn --exclude-dir=update '^<<<<<<<' .
$ diff -rq -x openapi.yaml update/old update/new | grep '^Only in update/old'
```

Then finish the update:

1. Resolve each conflict that the first `grep` lists. Your lines are above `=======`, and the new
   import's are below it. Keep what the mock needs from both. If you cannot tell which side is
   right, ask the person. Delete the three marker lines.
2. Read each file that the last command lists. The new version dropped it. If it is still in the
   mock, you edited it. Move the edits that the mock still needs. Ask the person before you delete
   the file.
3. If `patch` says `No file to patch`, you deleted a file that the spec changed. Decide whether
   the mock needs it again. If it does, copy it from `update/new`.
4. Delete `update`.
5. Run `liar check`. Then go back to step 6, "Loop until it exits 0". An update without a conflict
   can still be wrong.
6. In your summary, name each conflict and how you resolved it.
