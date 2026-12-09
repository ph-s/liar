---
name: check
description: Runs liar's own checks over every liar mock in the repository and reports what fails, without changing a file. Use when the user is about to commit, when a mock answers what nobody expected, or when the user asks whether the mocks are still right.
allowed-tools: Bash(liar version) Bash(liar check:*) Bash(liar test:*) Bash(liar routes:*)
---

# Check the mocks

Each command here reads a mock and serves nothing. Each one exits 0 when nothing is wrong, and 3
when something is. Change no file in this skill. Report, and let the user choose what to fix.

## 1. Before you start

1. Run `liar version`.
2. If `liar` is not found, use the `liar:install` skill. Then start this skill again.

## 2. Find the mocks

1. If the user named a mock, use only that one.
2. Otherwise, find each `liar.jsonnet` and `liar.json` in the repository. Leave out the
   `update/` folders and `.liar/lib/`.

## 3. Check each mock

For each liar file, run these three commands in this order:

1. `liar check <file>`. It reports a router that does not load, a route that probably means
   something else, and a record in `data/` that breaks its schema.
2. `liar test <file>`. It runs the tests in the `tests/` folder beside the file.
3. `liar test --coverage <file>`. It lists each part of the spec that no test shows. Run it only
   if the header of the liar file names a spec. A mock from `liar init` names none.

If `liar check` reports that the router does not load, skip the other two for that mock.

## 4. Report

For each mock, tell the user:

- its folder, and whether each command exited 0
- each problem, with the file and line the command printed
- what is open in the spec, as a count and the first few items

To see the routes of a mock, run `liar routes <file>`.

To fix a problem, the agent reads `liar docs` first. In a session with the mock's MCP server, the
`log` tool shows what a client sent.
