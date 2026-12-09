# examples/llm-frontend/: a mock model a chat frontend connects to. The subject is that each of
# its four APIs answers in its own shape, from one scenario a model name or a `liar:` keyword
# picks. ?tokens_per_second=1000 keeps each stream to a millisecond a piece, except where the
# pace is what a step checks.

# ── connecting: the model list in OpenAI's shape, one model per scenario
GET {{host}}/v1/models

HTTP 200
[Asserts]
jsonpath "$.object" == "list"
jsonpath "$.data" count == 15
jsonpath "$.data[?(@.id == 'liar-lorem')].object" == "model"
jsonpath "$.data[?(@.id == 'liar-echo')].owned_by" == "liar"


# ── the same path in Anthropic's shape, told apart by the header an Anthropic client sends
GET {{host}}/v1/models
anthropic-version: 2023-06-01

HTTP 200
[Asserts]
jsonpath "$.data" count == 15
jsonpath "$.data[0].type" == "model"
jsonpath "$.data[0].created_at" == "2025-04-01T12:34:56Z"
jsonpath "$.has_more" == false
jsonpath "$.first_id" == "liar-code"
jsonpath "$.last_id" == "liar-unicode"


# ── Ollama's model list names each model with a tag, and its version
GET {{host}}/api/tags

HTTP 200
[Asserts]
jsonpath "$.models" count == 15
jsonpath "$.models[0].name" == "liar-code:latest"
jsonpath "$.models[0].digest" matches /^[0-9a-f]{64}$/

GET {{host}}/api/version

HTTP 200
[Asserts]
jsonpath "$.version" == "0.13.0"

GET {{host}}/

HTTP 200
[Asserts]
header "Content-Type" == "text/plain"
body == "liar: a mock model is running\n"


# ── Chat Completions, streamed: a role chunk, 112 pieces, a stop chunk, the usage chunk the
# request asked for, and [DONE]. The pieces are four characters, cut inside words.
POST {{host}}/v1/chat/completions?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-lorem", "stream": true, "stream_options": {"include_usage": true}, "messages": [{"role": "user", "content": "hi"}]}

HTTP 200
[Asserts]
header "Content-Type" == "text/event-stream"
body startsWith "data: {\"choices\":[{\"delta\":{\"content\":\"\",\"role\":\"assistant\"},\"finish_reason\":null,\"index\":0}],\"created\":1743510896,\"id\":\"chatcmpl-liar\",\"model\":\"liar-lorem\",\"object\":\"chat.completion.chunk\"}\n\n"
body contains "data: {\"choices\":[{\"delta\":{\"content\":\"Lore\"},\"finish_reason\":null,\"index\":0}]"
body contains "data: {\"choices\":[{\"delta\":{\"content\":\"m ip\"},\"finish_reason\":null,\"index\":0}]"
body contains "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\",\"index\":0}]"
body contains "data: {\"choices\":[],\"created\":1743510896,\"id\":\"chatcmpl-liar\",\"model\":\"liar-lorem\",\"object\":\"chat.completion.chunk\",\"usage\":{\"completion_tokens\":112,"
body endsWith "\n\ndata: [DONE]\n\n"
body split "\n\n" count == 117


# ── without "stream": true, one chat.completion. A model the mock does not list answers the
# default scenario, under the name the request sent.
POST {{host}}/v1/chat/completions?tokens_per_second=1000
Content-Type: application/json
{"model": "some-real-model", "messages": [{"role": "user", "content": "hi"}]}

HTTP 200
[Asserts]
header "Content-Type" == "application/json"
jsonpath "$.object" == "chat.completion"
jsonpath "$.model" == "some-real-model"
jsonpath "$.choices[0].finish_reason" == "stop"
jsonpath "$.choices[0].message.content" startsWith "Lorem ipsum dolor sit amet, consectetur adipiscing elit"
jsonpath "$.choices[0].message.content" endsWith "id est laborum."
jsonpath "$.usage.completion_tokens" == 112


# ── a reply cut off by the token limit
POST {{host}}/v1/chat/completions?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-length", "messages": [{"role": "user", "content": "hi"}]}

HTTP 200
[Asserts]
jsonpath "$.choices[0].finish_reason" == "length"
jsonpath "$.choices[0].message.content" == "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor incididunt ut labore "


# ── the pace: the first piece waits 300 ms and each other one 1000/200 = 5 ms, so 112 pieces
# take at least 300 + 111 * 5 = 855 ms
POST {{host}}/v1/chat/completions?tokens_per_second=200
Content-Type: application/json
{"model": "liar-lorem", "stream": true}

HTTP 200
[Asserts]
duration >= 855


# ── the same pace on Ollama's NDJSON: the delays are waited there too, not only in events
POST {{host}}/api/chat?tokens_per_second=200
Content-Type: application/json
{"model": "liar-lorem"}

HTTP 200
[Asserts]
header "Content-Type" == "application/x-ndjson"
duration >= 855


# ── Responses, streamed: named events, sequence_number from 0, 4 + 112 + 4 events, and no [DONE]
POST {{host}}/v1/responses?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-lorem", "stream": true, "input": "hi", "instructions": "be brief"}

HTTP 200
[Asserts]
header "Content-Type" == "text/event-stream"
body startsWith "event: response.created\ndata: {\"response\":{\"created_at\":1743510896,\"error\":null,\"id\":\"resp_liar\",\"incomplete_details\":null,\"model\":\"liar-lorem\",\"object\":\"response\",\"output\":[],\"status\":\"in_progress\",\"usage\":null},\"sequence_number\":0,\"type\":\"response.created\"}\n\n"
body contains "event: response.output_text.delta\ndata: {\"content_index\":0,\"delta\":\"Lore\",\"item_id\":\"msg_liar\",\"logprobs\":[],\"output_index\":0,\"sequence_number\":4,\"type\":\"response.output_text.delta\"}\n\n"
body contains "event: response.output_text.done\n"
body contains "\"output_tokens\":112,"
body endsWith "\"sequence_number\":119,\"type\":\"response.completed\"}\n\n"
body not contains "[DONE]"
body split "\n\n" count == 121


# ── Responses, not streamed: the response object, and "incomplete" for a cut-off reply
POST {{host}}/v1/responses?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-length", "input": [{"role": "user", "content": [{"type": "input_text", "text": "hi"}]}]}

HTTP 200
[Asserts]
jsonpath "$.object" == "response"
jsonpath "$.status" == "incomplete"
jsonpath "$.incomplete_details.reason" == "max_output_tokens"
jsonpath "$.output[0].content[0].type" == "output_text"
jsonpath "$.output[0].content[0].text" endsWith "ut labore "


# ── Anthropic Messages, streamed: message_start, a text block with a ping, message_delta with
# the stop reason, message_stop
POST {{host}}/v1/messages?tokens_per_second=1000
Content-Type: application/json
anthropic-version: 2023-06-01
{"model": "liar-length", "max_tokens": 10, "stream": true, "messages": [{"role": "user", "content": "hi"}]}

HTTP 200
[Asserts]
header "Content-Type" == "text/event-stream"
body startsWith "event: message_start\ndata: {\"message\":{\"content\":[],\"id\":\"msg_liar\",\"model\":\"liar-length\",\"role\":\"assistant\",\"stop_reason\":null,\"stop_sequence\":null,\"type\":\"message\",\"usage\":{\"input_tokens\":"
body contains "event: content_block_start\ndata: {\"content_block\":{\"text\":\"\",\"type\":\"text\"},\"index\":0,\"type\":\"content_block_start\"}\n\nevent: ping\ndata: {\"type\":\"ping\"}\n\n"
body contains "event: content_block_delta\ndata: {\"delta\":{\"text\":\"Lore\",\"type\":\"text_delta\"},\"index\":0,\"type\":\"content_block_delta\"}\n\n"
body contains "event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"max_tokens\",\"stop_sequence\":null},\"type\":\"message_delta\",\"usage\":{\"output_tokens\":25}}\n\n"
body endsWith "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"


# ── Anthropic Messages, not streamed
POST {{host}}/v1/messages?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-lorem", "max_tokens": 1000, "system": "be brief", "messages": [{"role": "user", "content": "hi"}]}

HTTP 200
[Asserts]
jsonpath "$.type" == "message"
jsonpath "$.stop_reason" == "end_turn"
jsonpath "$.content[0].type" == "text"
jsonpath "$.content[0].text" startsWith "Lorem ipsum"
jsonpath "$.usage.output_tokens" == 112


# ── Ollama, streamed unless the request says otherwise: one line per piece, then done. A
# model named with its tag picks the scenario as it does without one.
POST {{host}}/api/chat?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-length:latest", "messages": [{"role": "user", "content": "hi"}]}

HTTP 200
[Asserts]
header "Content-Type" == "application/x-ndjson"
body startsWith "{\"created_at\":\"2025-04-01T12:34:56Z\",\"done\":false,\"message\":{\"content\":\"Lore\",\"role\":\"assistant\"},\"model\":\"liar-length:latest\"}\n"
body contains "\"done\":true,\"done_reason\":\"length\",\"eval_count\":25,"
body split "\n" count == 27


POST {{host}}/api/chat?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-lorem", "stream": false, "messages": [{"role": "user", "content": "hi"}]}

HTTP 200
[Asserts]
header "Content-Type" == "application/json"
jsonpath "$.done" == true
jsonpath "$.message.content" startsWith "Lorem ipsum"


# ── liar:echo, with any model and any API, answers with what the frontend sent. The value of a
# credential is hidden; a long string, such as a pasted image, keeps only its start.
POST {{host}}/v1/chat/completions?tokens_per_second=1000
Content-Type: application/json
Authorization: Bearer sk-not-a-real-key
Origin: http://localhost:3000
{"model": "some-real-model", "messages": [{"role": "system", "content": "be kind"}, {"role": "user", "content": [{"type": "text", "text": "show me liar:echo."}, {"type": "image_url", "image_url": {"url": "data:image/png;base64,AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}}]}]}

HTTP 200
[Asserts]
jsonpath "$.model" == "some-real-model"
jsonpath "$.choices[0].message.content" startsWith "liar received `POST /v1/chat/completions?tokens_per_second=1000`.\n\n- model: `some-real-model`\n- streamed: false\n- messages: 2 (system 1, user 1)\n- the last user message: \"show me liar:echo.\"\n"
jsonpath "$.choices[0].message.content" contains "\"Authorization\": \"(hidden, 24 characters)\""
jsonpath "$.choices[0].message.content" not contains "sk-not-a-real-key"
jsonpath "$.choices[0].message.content" contains "\"Origin\": \"http://localhost:3000\""
jsonpath "$.choices[0].message.content" contains "AAAA... (1022 characters)"


# ── the keyword works the same through Anthropic's API, with the system prompt counted
POST {{host}}/v1/messages?tokens_per_second=1000
Content-Type: application/json
x-api-key: not-a-real-key
{"model": "claude-anything", "system": "be kind", "messages": [{"role": "user", "content": "liar:echo"}]}

HTTP 200
[Asserts]
jsonpath "$.content[0].text" contains "- messages: 2 (system 1, user 1)\n"
jsonpath "$.content[0].text" contains "\"X-Api-Key\": \"(hidden, 14 characters)\""


# ── liar:help lists every scenario; an unknown name says so first
POST {{host}}/api/chat?tokens_per_second=1000
Content-Type: application/json
{"stream": false, "messages": [{"role": "user", "content": "liar:help"}]}

HTTP 200
[Asserts]
jsonpath "$.message.content" startsWith "Pick a model, or write `liar:<scenario>` in a message"
jsonpath "$.message.content" contains "- `liar:markdown`: "

POST {{host}}/api/chat?tokens_per_second=1000
Content-Type: application/json
{"stream": false, "messages": [{"role": "user", "content": "liar:nope"}]}

HTTP 200
[Asserts]
jsonpath "$.message.content" startsWith "There is no scenario called `nope`."


# ── each error in each API's own shape
POST {{host}}/v1/chat/completions?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-error-401"}

HTTP 401
[Asserts]
jsonpath "$.error.type" == "invalid_request_error"
jsonpath "$.error.code" == "invalid_api_key"
jsonpath "$.error.param" == null

POST {{host}}/v1/responses?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-error-429"}

HTTP 429
[Asserts]
header "Retry-After" == "1"
jsonpath "$.error.type" == "rate_limit_error"

POST {{host}}/v1/messages?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-error-overloaded"}

HTTP 529
[Asserts]
header "request-id" == "req_liar"
jsonpath "$.type" == "error"
jsonpath "$.error.type" == "overloaded_error"
jsonpath "$.request_id" == "req_liar"

POST {{host}}/v1/chat/completions?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-error-overloaded"}

HTTP 503
[Asserts]
jsonpath "$.error.code" == "server_is_overloaded"

POST {{host}}/api/chat?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-error-500"}

HTTP 500
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "internal server error"


# ── flaky: every second request to a route is rate limited, so two in a row get one of each
POST {{host}}/v1/responses?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-flaky"}

HTTP *
[Captures]
first: status

POST {{host}}/v1/responses?tokens_per_second=1000
Content-Type: application/json
{"model": "liar-flaky"}

HTTP *
[Asserts]
status != {{first}}
status >= 200
