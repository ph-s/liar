# Examples

Fourteen small, complete routers, in the repository's `examples/` directory and in the binary.
Each file's header comment is its documentation. `liar init <name>` copies one into the current
folder, and from a clone, `liar serve examples/<name>/liar.jsonnet` runs one in place.

| example | teaches |
|---|---|
| [`minimal`](https://github.com/ph-s/liar/blob/main/examples/minimal/liar.jsonnet) | the whole convention in one file: a static route, and a paged list and a lookup from `liar/api.libsonnet` |
| [`static`](https://github.com/ph-s/liar/blob/main/examples/static/liar.jsonnet) | the smallest useful mock: every route serves an imported JSON file |
| [`static-status`](https://github.com/ph-s/liar/blob/main/examples/static-status/liar.jsonnet) | a static table built from data: `for` in the key position makes one route per row |
| [`status`](https://github.com/ph-s/liar/blob/main/examples/status/liar.jsonnet) | every HTTP status code as its own route, and a route that fails every third call |
| [`validate`](https://github.com/ph-s/liar/blob/main/examples/validate/liar.jsonnet) | `schema.validate` for a request's shape, and plain Jsonnet for the business rules. [The guide](guides/validation.md) walks a smaller version |
| [`component-test`](https://github.com/ph-s/liar/blob/main/examples/component-test/liar.jsonnet) | the mock as the double in a component test: it serves the page under test, rejects any order that breaks the contract with a `500` marked `rejected`, and [sends](reference/router.md#calling-back-send) a payment's webhook |
| [`auth-apikey`](https://github.com/ph-s/liar/blob/main/examples/auth-apikey/liar.jsonnet) | a shared-secret header, checked by a guard that wraps the protected body |
| [`auth-basic`](https://github.com/ph-s/liar/blob/main/examples/auth-basic/liar.jsonnet) | decoding `Authorization: Basic`, and sending the `WWW-Authenticate` challenge most mocks skip |
| [`auth-bearer`](https://github.com/ph-s/liar/blob/main/examples/auth-bearer/liar.jsonnet) | bearer tokens and scopes: the 401/403 split |
| [`auth-jwt`](https://github.com/ph-s/liar/blob/main/examples/auth-jwt/liar.jsonnet) | verifying a token with `liar/jwt.libsonnet`: signature, `exp` and `nbf`, issuer, audience and scope, with a sample token for each failure |
| [`crud`](https://github.com/ph-s/liar/blob/main/examples/crud/liar.jsonnet) | a mock that remembers: CRUD in a line each, a `POST` that refuses a task with no title, and an action route. [The guide](guides/writes.md) |
| [`proxy`](https://github.com/ph-s/liar/blob/main/examples/proxy/liar.jsonnet) | one origin for a front end and its mock: undeclared paths go to the dev server with `{ proxy: URL }` |
| [`llm-frontend`](https://github.com/ph-s/liar/blob/main/examples/llm-frontend/liar.jsonnet) | a mock model for testing a chat frontend: the OpenAI, Anthropic and Ollama APIs, with a scenario per model (markdown, a slow stream, a cut-off reply, each error) |
| [`echo`](https://github.com/ph-s/liar/blob/main/examples/echo/liar.jsonnet) | what a route is given: every path answers with the whole request object, the quickest way to see how a header or a repeated query parameter arrives |
