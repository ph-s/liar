# Contributing to liar

liar is open source under the [Apache License 2.0](LICENSE), but it does not take outside
contributions. This page says how to help anyway.

## How to help

- **A bug:** open an issue. The form asks for the smallest `liar.jsonnet` that shows the problem,
  the request, and what came back.
- **A feature:** open an issue that says what you are trying to do. Mocks and scripts are built on
  the envelope, the `Liar` markers, exit codes and the built-in libraries, so a change to one is a
  decision, not a patch.
- **A question or an idea:** ask in [Discussions](https://github.com/ph-s/liar/discussions).
- **A vulnerability:** follow [`SECURITY.md`](SECURITY.md). Do not open an issue.

Pull requests are open to collaborators only. A collaborator runs `just hooks` once, so that each
commit passes `just check` first, and runs `just lint` and `just systest` before asking for a
review. A pull request's title is a [Conventional Commit](https://www.conventionalcommits.org/),
such as `fix(router): reject duplicate params at load`: it becomes the commit on `main` and a line
of the next release's notes.

## Versions

A release is a tag `vX.Y.Z` with its notes on the
[releases page](https://github.com/ph-s/liar/releases), which is the changelog. Before 1.0, a
release that breaks something you rely on raises `Y`, and one that adds or fixes something raises
`Z`. [Features and maturity](https://liar.ph-s.ch/docs/reference/features.html) says how settled
each part is. Only the latest release is supported, as [`SECURITY.md`](SECURITY.md) says.

The [code of conduct](CODE_OF_CONDUCT.md) applies in every space the project
uses.
