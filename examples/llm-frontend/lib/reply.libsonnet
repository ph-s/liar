// What the mock says, whichever API asked: the scenario a request picks, the
// text of the reply, and that text cut into token-sized pieces with the wait
// before each. The files beside this one turn a reply into the wire format of
// one API. Nothing here knows a wire format, so a scenario is written once and
// every API answers it the same way.

local lorem = std.rstripChars(importstr '../data/lorem.txt', '\n');

// Each scenario is a model the frontend can pick, named `liar-<name>`, and a
// keyword, `liar:<name>`, that picks it from inside a message. A field left
// out takes its value from the settings at the top of liar.jsonnet.
local scenarios = {
  lorem: { about: 'two paragraphs of lorem ipsum', text: lorem },
  markdown: { about: 'headings, lists, a table, quotes, math and a code block', text: importstr '../data/markdown.md' },
  code: { about: 'code blocks in several languages, a diff and a very long line', text: importstr '../data/code.md' },
  unicode: { about: 'emoji sequences, flags, CJK and right-to-left text, split across pieces', text: importstr '../data/unicode.txt' },
  long: { about: 'forty paragraphs, for scrolling and rendering speed', text: std.join('\n\n', [lorem for _ in std.range(1, 40)]) },
  echo: {
    about: 'what the frontend sent: the method, the path, the headers and the body',
    echo: true,
    // An echo can be long, and a reader wants it now, not at the pace of a model.
    tokensPerSecond: 500,
  },
  slow: { about: 'lorem ipsum at 2 tokens a second, for the stop button', text: lorem, tokensPerSecond: 2 },
  'slow-start': { about: 'lorem ipsum after a 10 second wait, for spinners and timeouts', text: lorem, firstTokenMs: 10000 },
  // Cut in the middle of a word, as a model that hits its limit stops.
  length: { about: 'a reply cut off by the token limit, for a "continue" button', text: std.substr(lorem, 0, 100), finish: 'length' },
  empty: { about: 'a reply with no text', text: '' },
  flaky: { about: 'every second request is rate limited, for retries', text: lorem, flaky: true },
  'error-401': { about: 'an invalid API key', fails: 'auth' },
  'error-429': { about: 'a rate limit, with Retry-After', fails: 'rate' },
  'error-500': { about: 'a server error', fails: 'server' },
  'error-overloaded': { about: 'an overloaded server: 529 from Anthropic, 503 from the others', fails: 'overloaded' },
};

// The text of a message's content: a string as it is, or the text parts of a
// list of parts, each API's image and file parts left out.
local textOf(content) =
  if std.isString(content) then content
  else if std.isArray(content) then
    std.join('\n', [p.text for p in content if std.isObject(p) && std.isString(std.get(p, 'text', null))])
  else '';

// The keyword in a message: `liar:echo` anywhere in it, so a frontend that adds
// text around the message (a retrieved document, a template) still lets it
// through. Punctuation after it is not part of the name. It is not `/echo`:
// many frontends open a menu of their own on `/`, `#` or `@`, and keep the
// keyword from being sent.
local keywordOf(text) =
  local words = std.split(std.strReplace(std.strReplace(text, '\n', ' '), '\t', ' '), ' ');
  local names = [std.rstripChars(std.substr(w, 5, std.length(w) - 5), '.,;:!?)') for w in words if std.startsWith(w, 'liar:')];
  local named = [n for n in names if n != ''];
  if named == [] then null else named[0];

// The scenario a model name picks. `liar-markdown:latest` is how an Ollama
// frontend names `liar-markdown`. A model the mock does not list answers the
// default scenario, so a frontend that sends its own model name still works.
local fromModel(model, default) =
  local base = if std.isString(model) then std.split(model, ':')[0] else '';
  local name = if std.startsWith(base, 'liar-') then std.substr(base, 5, std.length(base) - 5) else '';
  if name in scenarios then name else default;

local help(asked) =
  (if asked == 'help' then '' else 'There is no scenario called `' + asked + '`.\n\n')
  + 'Pick a model, or write `liar:<scenario>` in a message to use one with any model:\n\n'
  + std.join('\n', ['- `liar:%s`: %s' % [n, scenarios[n].about] for n in std.objectFields(scenarios)])
  + '\n';

// The headers a frontend sends a credential in. An echo is shown in the chat,
// which the frontend may keep or sync, so it shows that a value came and how
// long it is, never the value. `liar serve -v` still prints it.
local secrets = ['Authorization', 'Proxy-Authorization', 'X-Api-Key', 'Api-Key', 'Cookie'];

// A pasted image or file arrives as one long base64 string. Shown whole, it
// would bury the rest of the request, so a long string keeps its start and
// says how long it was.
local shorten(v) =
  if std.isString(v) && std.length(v) > 1000 then std.substr(v, 0, 100) + '... (%d characters)' % std.length(v)
  else if std.isArray(v) then [shorten(x) for x in v]
  else if std.isObject(v) then { [k]: shorten(v[k]) for k in std.objectFields(v) }
  else v;

local echo(req, conv) =
  local headers = { [k]: if std.member(secrets, k) then '(hidden, %d characters)' % std.length(req.headers[k]) else req.headers[k] for k in std.objectFields(req.headers) };
  local roles = std.join(', ', ['%s %d' % [r, std.count(conv.roles, r)] for r in std.set(conv.roles)]);
  local json(v) = '```json\n' + std.manifestJsonEx(v, '  ') + '\n```';
  'liar received `%s %s`.\n\n' % [req.method, req.target]
  + '- model: `%s`\n' % conv.model
  + '- streamed: %s\n' % conv.stream
  + '- messages: %d (%s)\n' % [std.length(conv.roles), if roles == '' then 'none' else roles]
  + '- the last user message: %s\n\n' % (if conv.lastUser == '' then 'none' else std.manifestJson(conv.lastUser))
  + 'Headers:\n\n' + json(headers) + '\n\n'
  + 'Body:\n\n' + (if std.isString(req.body) then '```\n' + shorten(req.body) + '\n```' else json(shorten(req.body))) + '\n';

// Pieces of about one token each. A real tokenizer cuts inside words too, and
// that is what a frontend's markdown renderer has to survive: `**bo`, then
// `ld**`.
local cut(text, n) =
  if text == '' then []
  else [std.substr(text, i * n, n) for i in std.range(0, std.ceil(std.length(text) / n) - 1)];

// ?tokens_per_second= sets the pace of one request, from curl or a test. Only
// a whole number from 1 to 1000 counts: liar waits in whole milliseconds, so
// a faster pace would not be faster. Anything else is ignored.
local rateOf(req, default) =
  local q = std.get(req.query, 'tokens_per_second', '');
  local ok = std.length(q) > 0 && std.length(q) <= 4 && std.all([std.member('0123456789', c) for c in std.stringChars(q)]);
  if ok && std.parseInt(q) >= 1 && std.parseInt(q) <= 1000 then std.parseInt(q) else default;

{
  // The model names the mock lists, one per scenario.
  models:: ['liar-' + n for n in std.objectFields(scenarios)],

  // conversation reads what every API's request has in common: the model, a
  // stream or not, the role of each message, and the text of the last one
  // the user wrote. system is true when the API sends the system prompt
  // beside the messages and not as one of them.
  conversation(model, stream, messages, system=false)::
    local ms = [m for m in (if std.isArray(messages) then messages else []) if std.isObject(m)];
    local users = [m for m in ms if std.get(m, 'role', '') == 'user'];
    {
      model: if std.isString(model) then model else null,
      stream: stream,
      roles: (if system then ['system'] else []) + [std.toString(std.get(m, 'role', std.get(m, 'type', 'unknown'))) for m in ms],
      lastUser: if users == [] then '' else textOf(std.get(users[std.length(users) - 1], 'content', '')),
    },

  // of is the reply to one request: an error to answer, or the text, its
  // pieces each with the milliseconds to wait before it, why it ended, and
  // the token counts an API reports.
  of(settings, req, conv)::
    local asked = keywordOf(conv.lastUser);
    local name = if asked != null then asked else fromModel(conv.model, settings.scenario);
    local known = name in scenarios;
    local s = settings + (if known then scenarios[name] else { text: help(name) });
    local text = if std.get(s, 'echo', false) then echo(req, conv) else s.text;
    local pieces = cut(text, settings.charsPerToken);
    local pace = std.round(1000 / rateOf(req, s.tokensPerSecond));
    local rateLimited = std.get(s, 'flaky', false) && req.count.route % 2 == 0;
    {
      model: if conv.model != null then conv.model else 'liar-' + (if known then name else settings.scenario),
      fails: if rateLimited then 'rate' else std.get(s, 'fails', null),
      text: text,
      pieces: [{ text: pieces[i], delay: if i == 0 then s.firstTokenMs else pace } for i in std.range(0, std.length(pieces) - 1)],
      finish: std.get(s, 'finish', 'stop'),
      // Counted as a model would roughly count them, from the characters,
      // so a frontend that shows usage has a number that moves.
      inputTokens: std.ceil(std.length(std.manifestJsonMinified(req.body)) / settings.charsPerToken),
      outputTokens: std.length(pieces),
      // The milliseconds the pieces wait in all, for an API that reports how
      // long the answer took.
      waited: std.sum([p.delay for p in self.pieces]),
      // A reply that is not streamed comes after the time the stream would
      // take, so a slow scenario is slow for a client that does not stream
      // too. liar waits five minutes at most.
      delay: std.min(self.waited, 300000),
    },
}
