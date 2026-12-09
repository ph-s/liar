# With the liar plugin

The liar plugin gives Claude Code or Codex a skill for each step: install liar, write a mock, keep
it up to date, check it, and serve it in place of the real API. Each skill runs liar's own
commands, so you can run each of them yourself. With another agent, read
[With a coding agent](with-an-agent.md).

## Install the plugin

In Claude Code:

```text
/plugin marketplace add ph-s/liar
/plugin install liar@liar
```

In Codex:

```sh
codex plugin marketplace add ph-s/liar
codex plugin add liar@liar
```

The plugin holds no copy of liar. If `liar` is not on your `PATH`, run the `install` skill.

| skill | what it does |
|---|---|
| `install` | installs liar with Go, or finds that Docker's image is enough |
| `init` | starts a mock from one of liar's [examples](examples.md) |
| `import` | writes a mock from an OpenAPI spec, keeps the spec in `spec/`, and writes a README with a changelog |
| `update` | takes in a new version of the spec, keeps your edits, and adds the version to the changelog |
| `check` | runs `liar check`, `liar test` and `liar test --coverage` over every mock |
| `local` | serves a mock from the binary, for your app or your tests |
| `container` | writes an image of the mock for each version of its spec, and a compose service that loads it |

In Claude Code, run a skill as `/liar:import`, as the examples below do. In Codex, type `$` and
pick the skill. Each skill is one file of instructions in
[`plugin/skills/`](https://github.com/ph-s/liar/tree/main/plugin/skills), which you can read
before you run it.

## Write a mock from a spec

The skills expect one repository for each mock, with the mock at its root, the spec in `spec/`,
and a `README.md` whose changelog names each version of the spec. In an empty repository:

```text
/liar:import https://payments.example.com/openapi.yaml
```

The skill runs `liar import`, writes what the spec states only in words, writes tests until
`liar test --coverage` finds each part of the spec shown, writes the README, and adds the mock to
the agent's MCP servers. From the next session on, the agent has the mock running
([With a coding agent](with-an-agent.md#connect-liar-mcp)).

`/liar:local` serves the mock for your app and your tests. It picks a free port and names it. Ask
for a fixed one: `/liar:local on port 8080`.

## Load it in place of the real API

`/liar:container` writes an image of the mock that builds on liar's own image. liar's image serves
the `liar.jsonnet` in its working directory and names no folder of its own: the Dockerfile puts the
mock in a folder named for it.

<!-- liar:write Dockerfile -->
```dockerfile
# An image of the mock in this folder. The base image holds liar, which serves the
# liar.jsonnet in its working directory on port 8080, to every address the container
# has. The image names no folder of its own: this one is named for the mock.
ARG BASE_IMAGE=ghcr.io/ph-s/liar:latest
FROM ${BASE_IMAGE}
WORKDIR /payments-mock
COPY . .
```

Your pipeline builds and pushes it, tagged with the spec's version. In the repository of the app
under test, `/liar:container` writes a compose service that loads it:

<!-- liar:write compose.yaml -->
```yaml
# The payments API, answered by its mock: the image of the mock's repository,
# at the version of the spec the app is written against. The app reaches it by
# the name payments, on port 8080.
services:
  payments:
    image: registry.example.com/payments-mock:2.3.0
    # To serve a checkout of the mock as it is, and reload it on every save,
    # use these three in place of the image above:
    # image: ghcr.io/ph-s/liar:latest
    # volumes:
    #   - ../payments-mock:/payments-mock:ro
    # working_dir: /payments-mock
    environment:
      # End the server on a router's error, so a broken mock fails the run.
      LIAR_STRICT: "1"
    ports:
      - "8080:8080"
    # When the app calls the API by its real host name, answer to it too.
    # networks:
    #   default:
    #     aliases:
    #       - api.payments.example
```

The app reaches the mock by the service's name, `payments`, on port 8080. When the app moves to a
new version of the API, change the tag.

## Keep it up to date

When the API publishes a new version of its spec, run `/liar:update` with the new file or URL. It
applies what changed to your files, leaves each conflict for you, as
[Import again](guides/openapi.md#import-again) describes, and adds the version to the changelog.
`/liar:check` runs `liar check`, `liar test` and `liar test --coverage` over every mock in the
repository.
