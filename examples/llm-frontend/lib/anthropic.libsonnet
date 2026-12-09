// Anthropic's Messages API, as a frontend or an SDK pointed at a base URL with
// no /v1 calls it. The shapes follow Anthropic's API reference: a stream is
// named events, message_start first and message_stop last.

local time = import 'liar/time.libsonnet';
local reply = import 'reply.libsonnet';

local bodyOf(req) = if std.isObject(req.body) then req.body else {};

local errors = {
  auth: { status: 401, type: 'authentication_error', message: 'invalid x-api-key' },
  rate: { status: 429, type: 'rate_limit_error', message: 'Number of requests has exceeded your rate limit.' },
  server: { status: 500, type: 'api_error', message: 'Internal server error' },
  overloaded: { status: 529, type: 'overloaded_error', message: 'Overloaded' },
};

local fail(kind) = {
  local e = errors[kind],
  status: e.status,
  headers: { 'request-id': 'req_liar' } + (if kind == 'rate' then { 'Retry-After': '1' } else {}),
  body: { type: 'error', 'error': { type: e.type, message: e.message }, request_id: 'req_liar' },
};

{
  // The same path as OpenAI's list, told apart by the header every Anthropic
  // client sends.
  isAnthropic(req):: 'Anthropic-Version' in req.headers,

  models()::
    local data = [{ type: 'model', id: m, display_name: m, created_at: time.now() } for m in reply.models];
    { data: data, has_more: false, first_id: data[0].id, last_id: data[std.length(data) - 1].id },

  messages(settings, req)::
    local body = bodyOf(req);
    local stream = 'stream' in body && body.stream == true;
    local conv = reply.conversation(std.get(body, 'model'), stream, std.get(body, 'messages'), 'system' in body);
    local r = reply.of(settings, req, conv);
    local stop = if r.finish == 'length' then 'max_tokens' else 'end_turn';
    local message = {
      id: 'msg_liar',
      type: 'message',
      role: 'assistant',
      model: r.model,
      content: [{ type: 'text', text: r.text }],
      stop_reason: stop,
      stop_sequence: null,
      usage: { input_tokens: r.inputTokens, output_tokens: r.outputTokens },
    };
    local event(type, fields={}) = { event: type, data: { type: type } + fields };
    if r.fails != null then fail(r.fails)
    else if stream then {
      headers: { 'Content-Type': 'text/event-stream' },
      stream:
        [
          event('message_start', { message: message { content: [], stop_reason: null, usage+: { output_tokens: 1 } } }),
          event('content_block_start', { index: 0, content_block: { type: 'text', text: '' } }),
          event('ping'),
        ]
        + [event('content_block_delta', { index: 0, delta: { type: 'text_delta', text: p.text } }) { delay: p.delay } for p in r.pieces]
        + [
          event('content_block_stop', { index: 0 }),
          event('message_delta', { delta: { stop_reason: stop, stop_sequence: null }, usage: { output_tokens: r.outputTokens } }),
          event('message_stop'),
        ],
    } else { delay: r.delay, body: message },
}
