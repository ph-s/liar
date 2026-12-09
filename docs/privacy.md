# Privacy

liar collects nothing about you, and neither do these docs. The
[legal notice](legal.md) says who is responsible for both.

## The binary

liar sends no telemetry and checks for no updates. It reaches another server only when your
router tells it to, with a [`proxy`](reference/router.md#forwarding-a-request-proxy) route or a
[`send`](reference/router.md#calling-back-send) in a route's answer, or when you give a spec's URL
to [`liar import`](reference/commands.md#liar-import), to
[`liar test --coverage --spec`](reference/commands.md#liar-test), or to the MCP `test` tool's
`spec`. It fetches a spec with one `GET` and no credentials. `liar serve` also asks the address
you gave it whether a liar is already listening there. A `send` reaches only your own machine
unless you name another host with `--send-to`, or every host with `--send-to-any`. A proxy route,
a `send` and the fetch of a spec go through the proxy `HTTP_PROXY` or `HTTPS_PROXY` names, if you
set one, except to your own machine. What a mock holds, including any personal data you put in
it, stays on your machine.

A web page you open in your browser runs on your machine too, and can send requests to the mock.
By default liar lets only a page from your own machine (a loopback address or a `localhost`
name) read the answers, and no page read or reset `/_liar/store`. `--cors-any` lets every page
read the routes. A page that points a host name of its own at `127.0.0.1` (DNS rebinding) is no
other origin to the browser, and liar answers any host name, so such a page can read the mock;
[`SECURITY.md`](https://github.com/ph-s/liar/blob/main/SECURITY.md) says what else is in reach.

## Downloads

liar comes from GitHub, as a release archive or the container image, or from the Go module proxy
through `go install`. Each of those services sees the download, under its own privacy statement.
The project receives no data about who downloaded it.

Claude Code and Codex download [the liar plugin](with-the-plugin.md) from this repository on
GitHub.
The plugin is text: instructions to the agent and file templates. It runs no code of its own, and
its install skill gets liar only from the places above.

## These docs

GitHub Pages hosts these docs and logs visits, under
[GitHub's privacy statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement).
Those logs are GitHub's; the project does not see them. The docs load nothing from any other
site, set no cookies and run no analytics. The same holds for the landing page, which GitHub Pages
serves beside the docs, and the page keeps nothing in your browser at all.

Your browser's local storage keeps two settings: the theme you chose, and whether the sidebar is
open, so the next page opens the same way. They never leave your browser, and clearing this
site's data removes them.

## Reports

A report under the [Code of Conduct](https://github.com/ph-s/liar/blob/main/CODE_OF_CONDUCT.md)
to <liar@ph-s.ch>, or a security report through GitHub, is read by the maintainer and used only to
handle it. It is shared only as far as handling it needs. To have yours deleted, write to the same
address.
