# Jsonnet for mocks

Jsonnet is JSON with comments, variables, functions, conditionals and imports. Every JSON file is
already valid Jsonnet, so the fixtures and sample responses you have work as they are, and you
add code only where an answer depends on the request. This page goes through the parts of the
language a mock uses. Each part builds on the one before. [jsonnet.org](https://jsonnet.org) has
the rest.

<!-- liar:root /home/you/probe -->

## Try each step with `liar eval`

`liar eval` prints what a Jsonnet file evaluates to, as JSON, and serves nothing. Save each
example on this page in its own file, in an empty folder, and run `liar eval` on it.

## 1. JSON is Jsonnet

A JSON object is a Jsonnet object. Jsonnet only relaxes the syntax: keys need no quotes, strings
can take single quotes, a trailing comma is fine, and `//` starts a comment.

<!-- liar:write user.jsonnet -->
```jsonnet
// A comment. Keys need no quotes, strings take single quotes, and a trailing comma is fine.
{
  id: 1,
  name: 'Alice',
  tags: ['admin',],
}
```

<!-- liar:run -->
```sh
$ liar eval user.jsonnet
{
  "id": 1,
  "name": "Alice",
  "tags": [
    "admin"
  ]
}
```

## 2. Name a value with `local`

`local` gives a value a name, so it is written once and used wherever it is needed. A `local` ends
with `;` and is not part of the output.

<!-- liar:write local.jsonnet -->
```jsonnet
local alice = { id: 1, name: 'Alice' };

{
  me: alice,
  team: [alice, { id: 2, name: 'Bob' }],
}
```

<!-- liar:run -->
```sh
$ liar eval local.jsonnet
{
  "me": {
    "id": 1,
    "name": "Alice"
  },
  "team": [
    {
      "id": 1,
      "name": "Alice"
    },
    {
      "id": 2,
      "name": "Bob"
    }
  ]
}
```

## 3. Read a fixture with `import`

`import` reads another file and gives its value, so a fixture stays in a JSON file of its own.
The path is relative to the file that imports it. Save this as `users.json`:

<!-- liar:write users.json -->
```json
[
  { "id": 1, "name": "Alice", "status": "active" },
  { "id": 2, "name": "Bob", "status": "away" }
]
```

<!-- liar:write import.jsonnet -->
```jsonnet
local users = import 'users.json';

{
  count: std.length(users),
  first: users[0].name,
}
```

<!-- liar:run -->
```sh
$ liar eval import.jsonnet
{
  "count": 2,
  "first": "Alice"
}
```

`std.length` is from Jsonnet's standard library, `std`, which every file can use.

## 4. A variant with `+`

`+` on two objects merges them: the right one's fields win. A variant of a fixture names only what
differs. `+:` on a field adds to what is there instead of replacing it.

<!-- liar:write variant.jsonnet -->
```jsonnet
local base = { id: 1, name: 'Alice', status: 'active', tags: ['admin'] };

{
  away: base + { status: 'away' },
  guest: base + { tags+: ['guest'] },
}
```

<!-- liar:run -->
```sh
$ liar eval variant.jsonnet
{
  "away": {
    "id": 1,
    "name": "Alice",
    "status": "away",
    "tags": [
      "admin"
    ]
  },
  "guest": {
    "id": 1,
    "name": "Alice",
    "status": "active",
    "tags": [
      "admin",
      "guest"
    ]
  }
}
```

## 5. A function

A `local` can take arguments. A function that returns an envelope is how an error shape is written
once for every route:

<!-- liar:write function.jsonnet -->
```jsonnet
local greet(name) = 'Hello, ' + name;
local notFound(id) = { status: 404, body: { message: 'no user ' + id } };

{
  a: greet('Alice'),
  b: notFound('9'),
}
```

<!-- liar:run -->
```sh
$ liar eval function.jsonnet
{
  "a": "Hello, Alice",
  "b": {
    "body": {
      "message": "no user 9"
    },
    "status": 404
  }
}
```

A route's `GET(req): …` is a function too, written as a field: it is short for
`GET: function(req) …`. `liar eval` cannot print a function, which is why the examples here call
theirs.

## 6. Choose with `if`

`if … then … else …` is an expression: it has a value, so it can be the whole answer of a route.

<!-- liar:write if.jsonnet -->
```jsonnet
local answer(id) = if id == 'me' then 'Alice' else 'someone else';

{
  a: answer('me'),
  b: answer('7'),
}
```

<!-- liar:run -->
```sh
$ liar eval if.jsonnet
{
  "a": "Alice",
  "b": "someone else"
}
```

## 7. Find a row

A path parameter names a row, and a route finds it in a list. `[u for u in users if …]` keeps the
rows for which the condition holds. `std.toString` is needed because a path parameter is a
string and the fixture's `id` is a number.

<!-- liar:write find.jsonnet -->
```jsonnet
local users = import 'users.json';
local byId(id) = [u for u in users if std.toString(u.id) == id];

{
  found: byId('2'),
  missing: byId('9'),
  names: [u.name for u in users],
}
```

<!-- liar:run -->
```sh
$ liar eval find.jsonnet
{
  "found": [
    {
      "id": 2,
      "name": "Bob",
      "status": "away"
    }
  ],
  "missing": [],
  "names": [
    "Alice",
    "Bob"
  ]
}
```

An empty list means no row matched: that is the route's `404`. `std.filter(function(u) …, users)`
does the same as the first form, and the tutorial uses it.

## 8. Hidden fields with `::`

A field written with `::` is hidden: other fields can read it, but it is not in the output. In a
router, a hidden field is how a value sits beside the routes without becoming one.

<!-- liar:write hidden.jsonnet -->
```jsonnet
{
  total:: 42,
  body: { total: $.total },
}
```

<!-- liar:run -->
```sh
$ liar eval hidden.jsonnet
{
  "body": {
    "total": 42
  }
}
```

`$` is the outermost object of the file.

## Two easy mistakes

**Reading a file as text.** `import 'data.json'` parses the file into a value. To send a file as
it is, such as a CSV, read it with `importstr 'data.csv'`, which gives one string.

**A keyword as a key.** `error` and `null` are Jsonnet keywords, so a key with either name needs
quotes: `{ 'error': 'x' }`. Without them, the file does not parse.

## A few more from the standard library

| write | for |
|---|---|
| `std.map(function(u) u.name, users)` | changing each row, as `[u.name for u in users]` does |
| `std.get(req.query, 'page', '1')` | a field that might not be there, with a default |
| `std.member(['a', 'b'], x)` | whether a value is in a list |
| `'%s is %d' % ['Alice', 36]` | building a string, as `printf` does |
| `std.parseInt('42')` | a string of digits as a number; any other string is an error, which the client gets as a `500` |

[jsonnet.org's tutorial](https://jsonnet.org/learning/tutorial.html) and its
[standard library](https://jsonnet.org/ref/stdlib.html) cover the whole language.

## Where next

[The tutorial](tutorial.md) builds a mock of a blog API with these parts.
