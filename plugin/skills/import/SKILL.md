---
name: import
description: Writes a liar mock from an OpenAPI 3.0, 3.1 or 3.2 spec, given as a file or a URL, keeps the spec in spec/, writes the mock's README with a changelog, and adds the mock to the agent's MCP servers. Use when the user has an OpenAPI spec of an API their code calls and wants a mock of it.
---

# Import a mock from an OpenAPI spec

`liar import` writes most of a mock from a spec: routes, records, schemas, checks and tests. You
then write only what the spec states in words. So two agents that import one spec get mocks that
answer alike.

The spec is the file or the URL that the user named. If they named none, ask for it.

## 1. Before you start

1. Run `liar version`.
2. If `liar` is not found, use the `liar:install` skill. Then start this skill again.

## 2. Choose the folder

A mock is one folder. It holds `liar.jsonnet` and the files it reads, the spec in `spec/`, and a
`README.md`. The usual place is the root of a repository that holds only this mock.

1. If the current folder or the repository root holds a `liar.jsonnet` from this spec, stop. Use
   the `liar:update` skill. It keeps the user's edits.
2. If the repository is new, or holds only the spec, use the repository root.
3. Otherwise, ask the user for the folder.

## 3. Import

1. If the spec is a file, copy it into `<folder>/spec/`. Keep its name. Then use that copy as
   `<spec>`.
2. If the spec is a URL, use the URL as `<spec>`. `liar import` keeps a copy in `<folder>/spec/`.
3. Run `liar import <spec> <folder> --dry-run`.
4. Show the user the files it lists and what it reports.
5. Run the same command without `--dry-run`.
6. If it exits 1, a file is in the way. Tell the user which. Do not use `--overwrite`.
7. If it exits 3 on a URL with a `401` or `403`, the spec needs a login. Ask the user to
   download it. Then import the file.
8. Run `liar check <folder>/liar.jsonnet`.
9. Run `liar test <folder>/liar.jsonnet`.

The folder must hold the spec. `liar test --coverage` reads it there. An image of the mock copies
the folder, and the `liar:update` skill starts from that copy.

## 4. Write what the spec states in words

1. Run `liar docs import`. Read all of it before you change a file.
2. Run `liar test --coverage <folder>/liar.jsonnet`.
3. If the user did not say how far to take the mock, ask the user before you write code. Group
   the `TODO(liar)` marks and the `open` lines by kind, and give the count of each kind. Ask which
   kinds to do.

   A large spec can leave hundreds of parts open. To write all of them takes long, and the user
   pays for it.
4. Do what `liar docs import` says, in `<folder>`, for the kinds the user chose. Step 3 of this
   skill ran the import already, so start at its report.
5. Stop its loop on `liar test --coverage` when the command exits 0. Also stop when each part that
   is still open is of a kind the user did not choose.

## 5. Serve the spec where the real API serves it

Many APIs serve their own spec, such as at `/openapi.json`. A client that reads it there, such as
a Swagger UI or a client generator, then reads it from the mock too. It is also how anyone checks
which version of the spec a running mock stands in for.

1. Find the path where the real API serves its spec. If you imported a URL on a host that the
   spec's `servers` names, use the URL's path. Otherwise, ask the user.
2. If the real API does not serve its spec, skip this step. Do not add a path that the real API
   does not have. A client of the mock must find what it finds on the real API, and no more.
3. Add the route to the last object in `liar.jsonnet`, beside `store::`. For a YAML spec, the
   route is:

   ```jsonnet
   '/openapi.yaml': {
     GET: { headers: { 'Content-Type': 'application/yaml' }, body: importstr 'spec/payments.yaml' },
   },
   ```

4. For a JSON spec, use `body: import 'spec/payments.json'` and no `headers`. Do not use
   `importstr` for JSON. liar then sends the whole file as one JSON string.
5. Run `liar check <folder>/liar.jsonnet`.
6. Run `liar routes <folder>/liar.jsonnet`. It lists the path.

liar sends a YAML spec byte for byte. It reads a JSON spec and sends it again with its keys
sorted. The route reads the file in `spec/`, so after the `liar:update` skill copies a new version
there, the route serves that version.

## 6. Write the README

The README says what the mock stands in for, where its spec came from, and how to run it. Its
changelog gets one entry for each version of the spec that the mock takes in. A repository host
shows it on the repository's front page.

1. Read [templates/README.md](templates/README.md).
2. Write `<folder>/README.md` from it. Use the spec's `info.title` and `info.version`, its file
   in `spec/`, and its URL. For a file, write where the user got it, or ask.
3. Write the path from step 5 in "Served at", and in the command that shows the version.
4. For a JSON spec, use `curl -s http://127.0.0.1:8080<path> | jq -r .info.version` as that
   command.
5. If the mock does not serve the spec, delete the "Served at" line and that command.
6. If a `README.md` is already there, keep it. Add the sections it does not have.

## 7. Add the mock to the agent's MCP servers

`liar mcp` gives the agent a running mock and tools to read it. It serves one file, so each mock
gets an entry of its own.

1. Find the file that the agent you run in reads. Claude Code reads `.mcp.json` at the
   repository root. Codex reads `.codex/config.toml` at the repository root. Read the file, if it
   exists.
2. If you run in Claude Code and `claude` is on `PATH`, add the server with a command. The
   command keeps every other server in `.mcp.json`. Run it at the repository root, because it
   writes `.mcp.json` in the current folder:

   ```sh
   claude mcp add --scope project liar -- liar mcp
   ```

   For a mock in a folder `payments/`, run
   `claude mcp add --scope project liar-payments -- liar mcp payments/liar.jsonnet`.
   If the command exits 1, the name is in use or `.mcp.json` is not valid JSON. The command
   changed nothing. Tell the user which. Then go to step 4.
3. Otherwise, add one server to the file. Keep every other server as it is.
   For a mock at the repository root, the server in `.mcp.json`, under `mcpServers`, is:

   ```json
   "liar": { "command": "liar", "args": ["mcp"] }
   ```

   The server in `.codex/config.toml` is:

   ```toml
   [mcp_servers.liar]
   command = "liar"
   args = ["mcp"]
   ```

   For a mock in a folder `payments/`, name the server `liar-payments` and give the arguments
   `["mcp", "payments/liar.jsonnet"]`.
4. Tell the user what the next session needs. Claude Code asks them to approve the server. Codex
   reads `.codex/config.toml` only in a project that they trust.

## 8. Report

Tell the user:

- the folder, and the spec in it
- the path where the mock serves the spec, if it does
- each resource the import did not make stateful, and the reason it gave
- what `liar test --coverage` still reports as open
- the MCP server you added, and the file it is in

To serve the mock, use the `liar:local` skill or the `liar:container` skill.
