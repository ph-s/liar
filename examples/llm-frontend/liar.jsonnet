// A mock model for testing a chat frontend: a chat UI, an agent's window, an
// app built on a provider's SDK. It speaks four APIs, so most frontends
// connect to it as they would to the real thing, and it answers with a
// scenario, not with a model's guess, so every run sends the same bytes.
//
// Connect a frontend with one of these base URLs, and any API key:
//
//   OpenAI, or "OpenAI compatible"   http://localhost:8080/v1
//   Anthropic                        http://localhost:8080
//   Ollama                           http://localhost:8080
//
// A frontend that runs in a container reaches the mock on the host's address,
// not on localhost, so start the mock with `liar serve --host 0.0.0.0` there.
//
// Pick a scenario in the frontend's model menu: `liar-markdown` answers a
// page of markdown, `liar-slow` answers 2 tokens a second, `liar-error-429`
// answers a rate limit. Or write `liar:<scenario>` anywhere in a message, to
// use one with any model. `liar:echo` answers with what the frontend sent,
// headers and body, with the value of an API key hidden. `liar:help` lists
// every scenario, and lib/reply.libsonnet is where they are written.
//
//   curl -sN localhost:8080/v1/chat/completions -H 'Content-Type: application/json' \
//     -d '{"model": "liar-lorem", "stream": true, "messages": [{"role": "user", "content": "hi"}]}'
//
// ?tokens_per_second= on a request sets its pace: a test wants a fast stream,
// a person watching wants a slow one.
//
// Each API is a file in lib/, and none of them holds a scenario: reply.libsonnet
// decides what to say, and openai.libsonnet, anthropic.libsonnet and
// ollama.libsonnet only say it in the shape of their API. A new scenario
// therefore answers in every API at once.
//
// What a stream from this mock cannot do: drop the connection before its end,
// as a network does. Every stream liar sends ends as it was declared.

local anthropic = import 'lib/anthropic.libsonnet';
local ollama = import 'lib/ollama.libsonnet';
local openai = import 'lib/openai.libsonnet';

// Change these, and every scenario changes with them. A scenario in
// lib/reply.libsonnet may set its own pace or first wait.
local settings = {
  // How fast the reply streams, in pieces of about one token.
  tokensPerSecond: 20,
  // How long the first piece waits, in milliseconds, so the frontend's
  // "thinking" state shows for a moment.
  firstTokenMs: 300,
  // How many characters make one piece. About four is one token of a real
  // model.
  charsPerToken: 4,
  // The scenario a model name the mock does not list answers.
  scenario: 'lorem',
  // The version the Ollama API reports. A frontend that wants a newer Ollama
  // says so when it connects: raise this.
  ollamaVersion: '0.13.0',
};

{
  // Both providers list models at this path. An Anthropic client sends an
  // Anthropic-Version header, and gets the list in Anthropic's shape.
  '/v1/models': {
    GET(req): { body: if anthropic.isAnthropic(req) then anthropic.models() else openai.models() },
  },
  '/v1/chat/completions': { POST(req): openai.chat(settings, req) },
  '/v1/responses': { POST(req): openai.responses(settings, req) },
  '/v1/messages': { POST(req): anthropic.messages(settings, req) },

  '/api/tags': { GET: { body: ollama.tags() } },
  '/api/version': { GET: { body: ollama.version(settings) } },
  '/api/chat': { POST(req): ollama.chat(settings, req) },

  // Some frontends check that the server is up with a request to its root.
  '/': { GET: { headers: { 'Content-Type': 'text/plain' }, body: 'liar: a mock model is running\n' } },
}
