# Security policy

## Reporting a vulnerability

Report it privately, through GitHub's private vulnerability reporting: on the repository's
**Security** tab, choose **Report a vulnerability**. Do not open a public issue for it.

Say what you ran, the liar file if one is involved, what you expected and what happened. A
report is acknowledged, and a confirmed one is fixed in a release, with a published advisory that
credits you unless you ask it not to.

## Supported versions

liar is pre-1.0. Only the latest release is supported. A fix ships as a new release.

## What is in scope

liar is a mock for development and tests. By design:

- **It listens on loopback by default.** `liar serve` binds `127.0.0.1:8080`, and `--host` widens
  that. Anyone who can reach a wider address can call every route and read what its routes wrote.
  The authentication examples are mocks of authentication, not authentication. Exposing a mock on
  a network you do not trust is a configuration to avoid, not a vulnerability.
- **A web page in your browser can reach a mock on loopback.** By default liar answers CORS only
  for a page on a loopback address or a `localhost` name, and under `/_liar/` for none, so a page
  from another site can send a request but cannot read the answer, and its browser sends no
  preflighted request, such as a `DELETE` of `/_liar/store`. It can still send what needs no
  preflight: a `GET`, or a form's `POST`, which a route acts on. `--cors-any` lets any page read
  every route and every upstream a proxy route reaches. liar answers whatever host name reaches it,
  so a mock can stand in for a real host, and so a page that points a name of its own at
  `127.0.0.1` (DNS rebinding) is the mock's own origin to the browser, and it reads the mock,
  `/_liar/store` included. liar adds no check of the `Host` header against this. Stop the mock
  when you browse sites you do not trust, or run it where your browser does not reach.
- **A liar file is a program.** Jsonnet's `import` and `importstr` read any file liar can read,
  and a route can serve it. Serve a router you wrote or read, as you would run a script.
- **The proxy does not verify the upstream's certificate.** A route that forwards with
  `{ proxy: URL }` skips verification on purpose: the upstream is usually a dev server with a
  self-signed certificate. Do not forward real credentials over a network you do not trust.
  `liar serve` also skips verification when it asks its own listener whether a liar answers, which
  only reaches the local port.

Worth a report:

- a request that crashes the server, which no request is meant to do;
- a mock that reaches the network when no route says so, since liar is meant to work offline;
- a flaw in how `liar import` or `liar mcp` handle what they are given.
