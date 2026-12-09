// OpenAI's two APIs, as a frontend or an SDK pointed at a base URL ending in
// /v1 calls them: Chat Completions, which most providers and local servers
// copy, and Responses, OpenAI's newer one. The field names follow OpenAI's
// API reference, and the event shapes of Responses follow its official
// Python SDK, whose types are generated from OpenAI's spec.

local time = import 'liar/time.libsonnet';
local reply = import 'reply.libsonnet';

local created = time.unix(time.now());
local bodyOf(req) = if std.isObject(req.body) then req.body else {};
local streams(body) = 'stream' in body && body.stream == true;

local errors = {
  auth: { status: 401, type: 'invalid_request_error', code: 'invalid_api_key', message: 'Incorrect API key provided.' },
  rate: { status: 429, type: 'rate_limit_error', code: 'rate_limit_exceeded', message: 'Rate limit reached for requests.' },
  server: { status: 500, type: 'server_error', code: null, message: 'The server had an error while processing your request.' },
  overloaded: { status: 503, type: 'service_unavailable_error', code: 'server_is_overloaded', message: 'The server is overloaded.' },
};

local fail(kind) = {
  local e = errors[kind],
  status: e.status,
  headers: if kind == 'rate' then { 'Retry-After': '1' } else {},
  body: { 'error': { message: e.message, type: e.type, param: null, code: e.code } },
};

{
  models():: {
    object: 'list',
    data: [{ id: m, object: 'model', created: created, owned_by: 'liar' } for m in reply.models],
  },

  chat(settings, req)::
    local body = bodyOf(req);
    local conv = reply.conversation(std.get(body, 'model'), streams(body), std.get(body, 'messages'));
    local r = reply.of(settings, req, conv);
    local base = { id: 'chatcmpl-liar', created: created, model: r.model };
    local chunk(delta, finish=null) = base {
      object: 'chat.completion.chunk',
      choices: [{ index: 0, delta: delta, finish_reason: finish }],
    };
    local usage = { prompt_tokens: r.inputTokens, completion_tokens: r.outputTokens, total_tokens: r.inputTokens + r.outputTokens };
    // The usage of a stream comes in one more chunk, with no choices, only
    // when the request asks for it.
    local options = std.get(body, 'stream_options', {});
    local wantsUsage = std.isObject(options) && std.get(options, 'include_usage', false) == true;
    if r.fails != null then fail(r.fails)
    else if conv.stream then {
      headers: { 'Content-Type': 'text/event-stream' },
      stream:
        [{ data: chunk({ role: 'assistant', content: '' }) }]
        + [{ data: chunk({ content: p.text }), delay: p.delay } for p in r.pieces]
        + [{ data: chunk({}, r.finish) }]
        + (if wantsUsage then [{ data: base { object: 'chat.completion.chunk', choices: [], usage: usage } }] else [])
        + [{ data: '[DONE]' }],
    } else {
      delay: r.delay,
      body: base {
        object: 'chat.completion',
        choices: [{ index: 0, message: { role: 'assistant', content: r.text }, finish_reason: r.finish }],
        usage: usage,
      },
    },

  responses(settings, req)::
    local body = bodyOf(req);
    local input = std.get(body, 'input', []);
    // input is one string, or a list of items, of which the messages have a
    // role. instructions is the system prompt, sent beside the input.
    local messages = if std.isString(input) then [{ role: 'user', content: input }] else input;
    local conv = reply.conversation(std.get(body, 'model'), streams(body), messages, 'instructions' in body);
    local r = reply.of(settings, req, conv);
    local incomplete = r.finish == 'length';
    local status = if incomplete then 'incomplete' else 'completed';
    local part(text) = { type: 'output_text', text: text, annotations: [] };
    local item(status, content) = { type: 'message', id: 'msg_liar', status: status, role: 'assistant', content: content };
    local response(status, output, usage) = {
      id: 'resp_liar',
      object: 'response',
      created_at: created,
      status: status,
      'error': null,
      incomplete_details: if status == 'incomplete' then { reason: 'max_output_tokens' } else null,
      model: r.model,
      output: output,
      usage: usage,
    };
    local final = response(status, [item(status, [part(r.text)])], {
      input_tokens: r.inputTokens,
      input_tokens_details: { cached_tokens: 0 },
      output_tokens: r.outputTokens,
      output_tokens_details: { reasoning_tokens: 0 },
      total_tokens: r.inputTokens + r.outputTokens,
    });
    local at = { item_id: 'msg_liar', output_index: 0, content_index: 0 };
    // Each event in order, with the wait before it. sequence_number counts
    // them from 0, so it is added once the list is whole.
    local events =
      [
        { e: { type: 'response.created', response: response('in_progress', [], null) } },
        { e: { type: 'response.in_progress', response: response('in_progress', [], null) } },
        { e: { type: 'response.output_item.added', output_index: 0, item: item('in_progress', []) } },
        { e: at { type: 'response.content_part.added', part: part('') } },
      ]
      + [{ e: at { type: 'response.output_text.delta', delta: p.text, logprobs: [] }, delay: p.delay } for p in r.pieces]
      + [
        { e: at { type: 'response.output_text.done', text: r.text, logprobs: [] } },
        { e: at { type: 'response.content_part.done', part: part(r.text) } },
        { e: { type: 'response.output_item.done', output_index: 0, item: final.output[0] } },
        { e: { type: 'response.' + status, response: final } },
      ];
    if r.fails != null then fail(r.fails)
    // Every event names its type twice, in the SSE event field and in the
    // data. Responses has no [DONE]: the last event ends the stream.
    else if conv.stream then {
      headers: { 'Content-Type': 'text/event-stream' },
      stream: [
        { event: events[i].e.type, data: events[i].e { sequence_number: i }, delay: std.get(events[i], 'delay', 0) }
        for i in std.range(0, std.length(events) - 1)
      ],
    } else { delay: r.delay, body: final },
}
