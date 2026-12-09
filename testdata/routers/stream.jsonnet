// Fixtures for `stream`, the envelope field a route answers a sequence of
// chunks with. Every route pins one rule of how a chunk is written or why a
// stream is refused; the end-to-end mock is examples/llm-frontend/.
local sse = { 'Content-Type': 'text/event-stream' };
local ndjson = { 'Content-Type': 'application/x-ndjson' };
local text = { 'Content-Type': 'text/plain; charset=utf-8' };

// ms is the query's ms as a number of milliseconds, 0 when absent.
local ms(req) = if 'ms' in req.query then std.parseInt(req.query.ms) else 0;

{
  // A string data is written as it is, any other value as compact JSON; a
  // line break in either starts another data: line, and CR and CRLF count as
  // one.
  '/sse': {
    GET: {
      headers: sse,
      stream: [
        { data: 'hello' },
        { data: { delta: 'a b', n: [1, 2] } },
        { event: 'note', id: '7', retry: 1500, data: 'two\nlines\r\nand\rthree' },
        { data: '' },
      ],
    },
  },
  // A retry or an id is a chunk of its own, with no data: the client takes it
  // and dispatches no event.
  '/sse-no-data': { GET: { headers: sse, stream: [{ retry: 3000 }, { id: '9' }, { id: '10', retry: 0 }] } },
  // null is a value like any other that is not a string: written as JSON.
  '/sse-null': { GET: { headers: sse, stream: [{ data: null }] } },

  // A comment is a chunk of its own or leads an event: one ": " line per line
  // of it, a bare ":" for an empty one. A client skips it, so a heartbeat is a
  // comment and no data.
  '/sse-comment': {
    GET: {
      headers: sse,
      stream: [
        { comment: 'ping' },
        { comment: 'two\nlines', event: 'tick', data: 1 },
        { comment: '' },
      ],
    },
  },

  // One JSON value per line, whatever it is: an object with a field named
  // delay is data, since a chunk's own fields are beside data, never in it.
  '/ndjson': {
    GET: {
      headers: ndjson,
      stream: [
        { data: { delay: 9, done: false } },
        { data: 'a string' },
        { data: [1, null, true] },
      ],
    },
  },
  '/jsonl': { GET: { headers: { 'Content-Type': 'application/jsonl' }, stream: [{ data: { a: 1 } }] } },

  // Any other type writes a string data as it is, with nothing between chunks.
  '/text': { GET: { headers: text, stream: [{ data: 'Hel' }, { data: 'lo, ' }, { data: 'world\n' }] } },

  // Under a JSON type too: a stream of a JSON document is its text in pieces.
  '/json-pieces': { GET: { headers: { 'Content-Type': 'application/json' }, stream: [{ data: '[1,' }, { data: '2]' }] } },

  '/empty': { GET: { status: 201, headers: text, stream: [] } },

  // Each chunk after the first waits ms; the first goes at once, and the
  // envelope's own delay comes before the headers.
  '/paced': {
    GET(req): {
      headers: text,
      stream: [{ data: 'a' }, { data: 'b', delay: ms(req) }, { data: 'c', delay: ms(req) }],
    },
  },
  '/late': { GET: { headers: text, delay: 30, stream: [{ data: 'x' }] } },
  // A body held back ms, for a wait that is not a stream's.
  '/held': { GET(req): { status: 503, headers: text, delay: ms(req), body: 'x' } },

  // A stream and a write together: the write is applied before anything is
  // sent, as for a body.
  '/write': {
    POST: { headers: text, stream: [{ data: 'ok' }], store: { notes: { n1: { said: 'ok' } } } },
  },

  // One chunk past bodyLimit, then a short one: -v and the tap cut the first
  // and keep the last whole.
  '/big': { GET: { headers: text, stream: [{ data: std.repeat('y', 5000) }, { data: 'end' }] } },

  // Refused, each for its own reason.
  '/both': { GET: { headers: text, body: 'x', stream: [] } },
  '/no-type': { GET: { stream: [{ data: 'x' }] } },
  '/bodiless': { GET: { status: 204, headers: text, stream: [] } },
  '/not-array': { GET: { headers: text, stream: { data: 'x' } } },
  '/bare-chunk': { GET: { headers: ndjson, stream: [{ data: 1 }, 2] } },
  '/no-data': { GET: { headers: text, stream: [{ delay: 5 }] } },
  '/sse-no-data-delay': { GET: { headers: sse, stream: [{ delay: 5 }] } },
  '/event-alone': { GET: { headers: sse, stream: [{ event: 'tick' }] } },
  '/unknown-key': { GET: { headers: sse, stream: [{ data: 'x', evnt: 'typo' }] } },
  '/event-in-ndjson': { GET: { headers: ndjson, stream: [{ data: 1, event: 'e' }] } },
  '/text-object': { GET: { headers: text, stream: [{ data: 'ok' }, { data: { a: 1 } }] } },
  '/delay-negative': { GET: { headers: text, stream: [{ data: 'x', delay: -1 }] } },
  '/delay-too-long': { GET: { headers: text, stream: [{ data: 'x', delay: 300001 }] } },
  '/delay-type': { GET: { headers: text, stream: [{ data: 'x', delay: '5' }] } },
  '/id-newline': { GET: { headers: sse, stream: [{ data: 'x', id: 'a\nb' }] } },
  '/comment-in-ndjson': { GET: { headers: ndjson, stream: [{ comment: 'ping' }] } },
  '/comment-type': { GET: { headers: sse, stream: [{ comment: 1 }] } },
  '/retry-negative': { GET: { headers: sse, stream: [{ data: 'x', retry: -1 }] } },
  '/retry-too-long': { GET: { headers: sse, stream: [{ data: 'x', retry: 1e30 }] } },
  // null is not a string, and is not read as an empty one.
  '/text-null': { GET: { headers: text, stream: [{ data: null }] } },
  '/event-null': { GET: { headers: sse, stream: [{ data: 'x', event: null }] } },
  '/id-null': { GET: { headers: sse, stream: [{ data: 'x', id: null }] } },
  '/comment-null': { GET: { headers: sse, stream: [{ comment: null }] } },

  store:: { notes: {} },
}
