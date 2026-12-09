# Guide: writing test data that stays useful

A mock that stands in for a real API for more than a day or two needs more rows than are worth
typing, and needs them to be the same rows tomorrow.

<!-- liar:root /home/you/shop -->

## Start from a plain JSON file

JSON is already Jsonnet, so a fixture is a `.json` file, imported. Have your agent write the
rows, type them, export them from a system you have, or make them once with any tool, and commit
the output. The committed file keeps tomorrow's rows the same as today's.

<!-- liar:write users.json -->
```json
[
  { "id": 1, "name": "Alice Archer", "email": "alice@example.com", "role": "admin" },
  { "id": 2, "name": "Bob Baker", "email": "bob@example.com", "role": "member" }
]
```

A route reshapes it with ordinary Jsonnet. Here, every row without its `email` and `role`:

<!-- liar:write public-users.jsonnet -->
```jsonnet
local users = import 'users.json';

[{ id: u.id, name: u.name } for u in users]
```

<!-- liar:run -->
```sh
$ liar eval public-users.jsonnet
[
  {
    "id": 1,
    "name": "Alice Archer"
  },
  {
    "id": 2,
    "name": "Bob Baker"
  }
]
```

## Seeded, once there are more rows than are worth typing

For hundreds of rows, derive them from a seed. Each member of
[`liar/rand.libsonnet`](../reference/builtins.md#liarrandlibsonnet) is a pure function of a seed:
the same seed gives the same value everywhere. They draw numbers, not names, so realistic text
comes from a list you commit, and `rand.pick` chooses from it:

<!-- liar:write names.json -->
```json
{
  "first": ["Alice", "Bob", "Carol", "Dave", "Erin", "Frank", "Heidi"],
  "last": ["Archer", "Baker", "Carter", "Dyer", "Fisher", "Mason", "Turner"]
}
```

<!-- liar:write gen-users.jsonnet -->
```jsonnet
local rand = import 'liar/rand.libsonnet';
local names = import 'names.json';

local seed(id) = id * 1000;

local user(id) = {
  local first = rand.pick(seed(id), names.first),
  local last = rand.pick(rand.derive(seed(id), 1), names.last),
  id: id,
  name: first + ' ' + last,
  email: std.asciiLower(first + '.' + last) + '@example.com',
};

[user(id) for id in std.range(1, 3)]
```

<!-- liar:run -->
```sh
$ liar eval gen-users.jsonnet
[
  {
    "email": "frank.dyer@example.com",
    "id": 1,
    "name": "Frank Dyer"
  },
  {
    "email": "heidi.carter@example.com",
    "id": 2,
    "name": "Heidi Carter"
  },
  {
    "email": "heidi.dyer@example.com",
    "id": 3,
    "name": "Heidi Dyer"
  }
]
```

Run it again and every byte is the same, so an assertion against `name` or `email` still passes
next week.

## Seed from the id, derive per field

**Seed each row from something stable it has, usually its own id.** Never seed from a counter, a
row's index in a page, or anything else that can shift. `id * 1000` above is one way: any
deterministic function of the id works.

**One seed for several fields needs `rand.derive`.** Picking `first` and `last` with the same seed
would tie them together: two lists of the same length, the same position in each, so `Frank` would
only ever be `Frank Mason`. `rand.derive(seed, salt)` makes an independent seed per field, salted
by a number you pick (`1` for `last` above, `2` for the next).

## How far this goes

The `rand` members suffice for a few hundred rows across a handful of entities. Past that,
generate the rows outside liar with any tool, and commit the JSON, as in the first section.
