---
name: init
description: Starts a new liar mock from one of the working examples in the liar binary, in a folder of its own, and adds it to the agent's MCP servers. Use when the user wants a mock API written by hand or by the agent and has no OpenAPI spec, or asks for a liar example.
---

# Start a mock from an example

`liar init` copies a working mock out of the binary. From then on its files belong to the user.
If the user has an OpenAPI spec, use the `liar:import` skill instead. It writes much more of the
mock.

## 1. Before you start

1. Run `liar version`.
2. If `liar` is not found, use the `liar:install` skill. Then start this skill again.

## 2. Choose the folder

A mock is one folder that holds `liar.jsonnet` and the files it reads. The usual place is the root
of a repository that holds only this mock.

1. If the current folder or the repository root already holds a `liar.jsonnet`, stop. Tell the
   user. A folder holds one mock.
2. If the repository is new, use the repository root.
3. Otherwise, ask the user for the folder.

## 3. Choose the example

1. Run `liar init`. It lists every example with one line about it.
2. If the list ends with an OpenAPI spec in the folder, tell the user. Offer the `liar:import`
   skill.
3. Choose the example closest to what the user asked for. If none is close, choose `minimal`.

`minimal` shows the whole convention in one file. `crud` remembers what a client writes.

## 4. Copy it

1. Run `liar init <example> <folder>`.
2. If it exits 1, a file is in the way. Tell the user which. Do not delete it.
3. Run `liar check <folder>/liar.jsonnet`. It exits 0 on an example as copied.

## 5. Add the mock to the agent's MCP servers

`liar mcp` gives the agent a running mock, tools to read it, and the skill that tells it how a
liar mock is written. It serves one file, so each mock gets an entry of its own.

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

## 6. Change it to what the user asked for

1. Run `liar docs`. Read it before you change a route. It is the text that `liar mcp` sends.
2. Change the routes and the files in `data/` to what the user asked for.
3. Run `liar check <folder>/liar.jsonnet` after each change.
4. Tell the user the folder, the routes (`liar routes <folder>/liar.jsonnet`), and the
   MCP server you added.

To serve the mock, use the `liar:local` skill or the `liar:container` skill.
