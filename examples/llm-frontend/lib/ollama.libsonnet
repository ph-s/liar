// Ollama's own API, as a frontend pointed at a base URL with no /v1 calls it:
// the model list and the version, which a frontend reads when it connects,
// and the chat, which streams one JSON object per line unless the request
// says "stream": false. The shapes follow Ollama's API documentation.

local time = import 'liar/time.libsonnet';
local reply = import 'reply.libsonnet';

local bodyOf(req) = if std.isObject(req.body) then req.body else {};
local ms = 1000000;  // Ollama counts durations in nanoseconds.

local errors = {
  auth: { status: 401, message: 'unauthorized' },
  rate: { status: 429, message: 'too many requests' },
  server: { status: 500, message: 'internal server error' },
  overloaded: { status: 503, message: 'server busy, please try again' },
};

local fail(kind) = {
  local e = errors[kind],
  status: e.status,
  headers: if kind == 'rate' then { 'Retry-After': '1' } else {},
  body: { 'error': e.message },
};

{
  // Ollama names every model with a tag. The digest is made from the name,
  // so it is the same on every run.
  tags():: {
    models: [
      {
        name: m + ':latest',
        model: m + ':latest',
        modified_at: time.now(),
        size: 0,
        digest: std.sha256(m),
        details: { parent_model: '', format: 'gguf', family: 'liar', families: ['liar'], parameter_size: '0B', quantization_level: 'none' },
      }
      for m in reply.models
    ],
  },

  version(settings):: { version: settings.ollamaVersion },

  chat(settings, req)::
    local body = bodyOf(req);
    local stream = !('stream' in body && body.stream == false);
    local conv = reply.conversation(std.get(body, 'model'), stream, std.get(body, 'messages'));
    local r = reply.of(settings, req, conv);
    local line(content, done) = { model: r.model, created_at: time.now(), message: { role: 'assistant', content: content }, done: done };
    local last(content) = line(content, true) {
      done_reason: r.finish,
      total_duration: r.waited * ms,
      load_duration: 0,
      prompt_eval_count: r.inputTokens,
      prompt_eval_duration: 0,
      eval_count: r.outputTokens,
      eval_duration: r.waited * ms,
    };
    if r.fails != null then fail(r.fails)
    else if stream then {
      headers: { 'Content-Type': 'application/x-ndjson' },
      stream: [{ data: line(p.text, false), delay: p.delay } for p in r.pieces] + [{ data: last('') }],
    } else { delay: r.delay, body: last(r.text) },
}
