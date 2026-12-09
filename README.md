<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/readme/lockup-glimpse-dark.svg">
    <img src=".github/readme/lockup-glimpse-light.svg" alt="liar" width="360">
  </picture>
</p>

liar: deterministic mock APIs from plain configuration that agents write, people read, and tests
trust.

*A consistent lie until the real API tells the truth.*

[![CI](https://github.com/ph-s/liar/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ph-s/liar/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/ph-s/liar)](https://github.com/ph-s/liar/releases)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Docs](https://img.shields.io/badge/docs-liar.ph--s.ch-4c7bcb)](https://liar.ph-s.ch/docs/)

> [!WARNING]
> **liar is experimental software.** It is a proof of concept and is not ready for production use.
> Before 1.0, any feature may change or be removed in any release without deprecation notice.
> The project also serves as a research project for AI-assisted development.
>
> See [Features and maturity](https://liar.ph-s.ch/docs/reference/features.html) for the status of each component.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/overview-dark.svg">
  <img src=".github/readme/overview-light.svg" alt="Your app, your tests and your coding agent send requests to liar, which answers in place of the real API. The real API may not be built yet, may be paid per call, or may be out of reach. A mock is built by your agent, from an API spec, or by hand.">
</picture>

A mock is a file of routes, `liar.json` or `liar.jsonnet`, that maps paths and methods to
responses. A route is either a value, which liar serves as it is, or a function that gets the
request and returns the response. Jsonnet extends JSON, so the sample responses you already have
are a mock as they are, and code goes only where an answer depends on the request.

```jsonnet
{
  // A value: the same answer to every request.
  '/health': { GET: { body: { ok: true } } },

  // A function of the request: the answer depends on what was asked.
  '/hello/{name}': {
    GET(req):
      if req.path.name == 'nobody'
      then { status: 404, body: { message: 'no such person' } }
      else { body: { hello: req.path.name } },
  },
}
```

The request has its method, path parameters, query, headers, cookies and body. The response has a
`status`, `headers` and a `body`. There is no template language to learn: logic, shared error
shapes and fixture files are Jsonnet functions, imports and objects.

Jsonnet has no random numbers and no clock, and the clock liar gives it stands still (`--clock`
sets it). So the same requests get the same bytes on every run and every machine, and a test can
assert on them. A write is returned with the response and kept in memory; a restart starts over
from the files. [The request and the answer](https://liar.ph-s.ch/docs/request-and-answer.html)
explains the rest.

## What makes it different

- **Logic and composition in one language.** A whole API grows from imports, shared templates and
  data files in a directory you commit. No second language and no program to maintain.
- **The same bytes on every run.** The frozen clock and seeded test data make a mock a test can
  hold to. A slow answer or a `503` lands on the same calls every run.
- **Answers you can tell apart.** When liar answers instead of your mock, such as a `404` for a
  path no route matches, a `Liar` header says why.
- **It starts from your OpenAPI spec.** `liar import` writes a mock of every operation, your
  coding agent finishes it, and `liar check` holds its data to the spec's schemas.
- **Built for coding agents.** `liar mcp` runs the mock as an MCP server and gives the agent the
  skill that teaches it liar. In Claude Code or Codex,
  [a plugin](https://liar.ph-s.ch/docs/with-the-plugin.html) adds a skill for each step from
  installing liar to serving the mock from a container.
- **Built for CI.** `liar check` and `liar test` fail the build on a mock that does not load or a
  failed test, and `liar serve --strict` stops on the first error a route raises
  ([CI guide](https://liar.ph-s.ch/docs/guides/ci.html)).
- **One binary, no account.** No runtime and no other service to install. It sends nothing off the
  machine unless your mock or your command tells it to: a route that proxies a request or sends a
  callback, or a spec you give by URL ([privacy](https://liar.ph-s.ch/docs/privacy.html)).

## Install

With Go 1.26.11 or later, on Linux, macOS or Windows:

```sh
go install github.com/ph-s/liar/cmd/liar@latest
```

Or download a binary for your system from the [releases page](https://github.com/ph-s/liar/releases)
and put `liar` on your `PATH`. `liar version` prints the version.

To serve a mock without installing liar, run the container image `ghcr.io/ph-s/liar` in the mock's
folder. It runs `liar serve` on port 8080:

```sh
docker run --rm -v "$PWD:$PWD" -w "$PWD" -p 8080:8080 ghcr.io/ph-s/liar
```

[Running liar in CI](https://liar.ph-s.ch/docs/guides/ci.html#run-it-from-the-container-image)
builds an image of a mock, and
[With the liar plugin](https://liar.ph-s.ch/docs/with-the-plugin.html#load-it-in-place-of-the-real-api)
has a compose file that loads one.

## Quick start

Save the router above as `liar.jsonnet` in an empty folder, then serve it:

```sh
$ liar serve
liar: listening on 127.0.0.1:8080
```

In another terminal:

```sh
$ curl localhost:8080/hello/world
{"hello":"world"}
$ curl -i localhost:8080/hello/nobody
HTTP/1.1 404 Not Found
...
{"message":"no such person"}
```

liar reloads the file when it changes, so edit a route and ask again.

To start from something larger, `liar init` lists fourteen working examples
([`examples/`](examples/), described in [Examples](https://liar.ph-s.ch/docs/examples.html)), and
`liar import openapi.yaml` writes a mock from an OpenAPI spec.

## Learn more

[The docs](https://liar.ph-s.ch/docs/) say how to use liar, and
[the landing page](https://liar.ph-s.ch/) says what liar is for in a few words.

[Getting started](https://liar.ph-s.ch/docs/getting-started.html) serves a first mock in a few
minutes. Then pick how you make your own:

- **Your coding agent writes it:** [With a coding agent](https://liar.ph-s.ch/docs/with-an-agent.html)
  connects `liar mcp` to any MCP client. In Claude Code or Codex,
  [the liar plugin](https://liar.ph-s.ch/docs/with-the-plugin.html) has a skill for each step.
- **You have an OpenAPI spec:** [From an OpenAPI spec](https://liar.ph-s.ch/docs/from-a-spec.html)
  writes a mock of every operation in one command, which your agent then finishes.
- **You write it by hand:** [the tutorial](https://liar.ph-s.ch/docs/tutorial.html) builds a small
  API from an empty folder.

[The request and the answer](https://liar.ph-s.ch/docs/request-and-answer.html) says what a route
is given and what it answers. [Commands](https://liar.ph-s.ch/docs/reference/commands.html) and
[current limits](https://liar.ph-s.ch/docs/limits.html) are in the reference and the appendix.

## Contributing

liar does not take outside pull requests. Report a bug or ask for a feature in an issue, and ask a
question in [Discussions](https://github.com/ph-s/liar/discussions). To report a vulnerability, see
[`SECURITY.md`](SECURITY.md). [`CONTRIBUTING.md`](CONTRIBUTING.md) says why. The
[issues](https://github.com/ph-s/liar/issues) list what is open.

## License

Copyright 2026 ph-s. liar is licensed under Apache-2.0, except its logo artwork: see
[`LICENSE`](LICENSE) and [`NOTICE`](NOTICE). [`TRADEMARK.md`](TRADEMARK.md) says how you may use the
name, the logo and the artwork. The [legal notice](https://liar.ph-s.ch/docs/legal.html) says who
is responsible for liar, and [privacy](https://liar.ph-s.ch/docs/privacy.html) what it collects.
