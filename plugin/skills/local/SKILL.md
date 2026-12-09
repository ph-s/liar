---
name: local
description: Serves a liar mock from the liar binary on this machine, so the code under test or the user can call it in place of the real API. Use when the user wants to run, start or try a mock, or point an app or a test at it, without a container.
---

# Serve a mock from the binary

`liar serve` serves one mock over HTTP on this machine. The code under test keeps its
configuration except for the address of the API. To serve the mock from a container or
compose instead, use the `liar:container` skill.

The agent's own session does not need this skill. A mock in the agent's MCP servers already runs
under `liar mcp`, and the `routes` tool gives its address.

## 1. Before you start

1. Run `liar version`.
2. If `liar` is not found, use the `liar:install` skill. Then start this skill again.
3. Find the mock's liar file. If there is more than one, ask the user which.
4. Run `liar check <file>`. If it exits 3, tell the user what it printed and stop.

## 2. Start the server

1. Run this in the background, so the session goes on:

   ```sh
   liar serve <file> --strict --port 0 2> "${TMPDIR:-/tmp}/liar-serve.log"
   ```

2. Read that log file until it has the line `liar: listening on 127.0.0.1:<port>`.
3. Tell the user the base URL, `http://127.0.0.1:<port>`.
4. Run `curl -s http://127.0.0.1:<port><path>` for one route that `liar routes <file>` lists.

`--port 0` takes a free port, so the server never collides with another. If the user needs a
fixed port, use `--port <port>` instead. `--strict` ends the server on a router's error. So a
broken mock shows as an exit code, not as a stream of `500`s.

## 3. Point the code at the mock

- If the code reads the API's address from a setting, set it to the base URL.
- If the code calls the API by its real host name, `https://api.example.com`, the mock must
  answer to that name with a certificate the code trusts. Do not do this without the user.
  Tell them that `liar serve --tls-ca` signs a certificate for any name from a certificate
  authority the code trusts, and that `liar serve --help` names the flags.
- If another machine or a container must reach the mock, add `--host 0.0.0.0`. Tell the user
  that every machine on the network can then reach it.

Do not commit a certificate authority's key. Whoever holds it can sign a certificate for any
site.

## 4. Read what happened

The log file has one line for each request. To see headers and bodies too, add `--verbose` when
you start the server. It prints every header, `Authorization` too, so use it only on a loopback
mock.

## 5. Stop the server

1. Stop the background process when the user is done, or at the end of the session.
2. Delete the log file.

liar keeps what clients write in memory only. It is gone when the server stops.
