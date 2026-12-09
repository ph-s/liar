# liar documentation

liar serves mock APIs from one file. A route answers with fixed JSON, or with Jsonnet that reads
the request and builds the answer. `liar serve` serves the file, and the same requests get the
same answers every time.

liar is made for coding agents to write the mock: it gives them the tools to check it and to see
what it answered. `liar import` starts a mock from an OpenAPI spec.

<img class="liar-light-only" src="theme/overview-light.svg" alt="Your app, your tests and your coding agent send requests to liar, which answers in place of the real API. The real API may not be built yet, may be paid per call, or may be out of reach. A mock is built by your agent, from an API spec, or by hand.">
<img class="liar-dark-only" src="theme/overview-dark.svg" alt="Your app, your tests and your coding agent send requests to liar, which answers in place of the real API. The real API may not be built yet, may be paid per call, or may be out of reach. A mock is built by your agent, from an API spec, or by hand.">

*A consistent liar:* the same request sequence always gets the same bytes. liar is one
binary and needs no network, and a mock is plain files in your repository. It is built for CI: a
failed test or a mock that does not load fails the build ([Running liar in CI](guides/ci.md)).

Jsonnet extends JSON, and JSON is what a REST API answers, so the sample responses you have are a
mock as they are. Code goes only where an answer depends on the request. liar does not:

- keep data past a restart: what clients write is in memory;
- check every request against a contract: a route validates only where you ask it to;
- record or replay traffic: a route can forward a request, but nothing is kept.

**liar is experimental.** Any feature may change or be removed in any release.
[Features](reference/features.md) lists what liar does.

## Install

liar is one binary. Install it one of two ways:

- **With Go:** `go install github.com/ph-s/liar/cmd/liar@latest`
- **A release binary:** download it from the [releases page](https://github.com/ph-s/liar/releases)
  and put `liar` on your `PATH`.

To serve a mock without installing liar, run the container image `ghcr.io/ph-s/liar` in the
mock's folder. It runs `liar serve` on port 8080:

```sh
docker run --rm -v "$PWD:$PWD" -w "$PWD" -p 8080:8080 ghcr.io/ph-s/liar
```

[Running liar in CI](guides/ci.md#run-it-from-the-container-image) builds an image of a mock, and
[With the liar plugin](with-the-plugin.md#load-it-in-place-of-the-real-api) has a compose file
that loads one.

The pages below assume `liar` is on your `PATH`.

## Where to start

[Getting started](getting-started.md) serves a first mock in a few minutes, and each Learn page
after it builds on the one before. Then pick how you make your own:

- **Your coding agent writes it:** [With a coding agent](with-an-agent.md). In Claude Code or
  Codex, [the plugin](with-the-plugin.md) has a skill for each step.
- **You have an OpenAPI spec:** [From an OpenAPI spec](from-a-spec.md).
- **You write it by hand:** [the tutorial](tutorial.md) is already that.
