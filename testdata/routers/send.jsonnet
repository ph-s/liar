// Fixtures for `send`, the envelope field a route asks liar to send requests
// with once its response is written. The request says what to send, so one
// route covers every shape a test needs; the end-to-end mock is
// examples/component-test/.
{
  // Answers 202 and sends what the request's body lists, as it lists it.
  '/send': {
    POST(req): { status: 202, body: { accepted: true }, send: req.body },
  },
  // The same, with no body: a status that has none.
  '/send-204': {
    POST(req): { status: 204, body: null, send: req.body },
  },
  // A response that waits a second before it is written.
  '/send-delay': {
    POST(req): { status: 202, body: {}, delay: 1000, send: req.body },
  },
  // A stream, and a send after it.
  '/send-stream': {
    POST(req): {
      headers: { 'Content-Type': 'text/event-stream' },
      stream: [{ data: 'one' }, { data: 'two' }],
      send: req.body,
    },
  },
  // A proxy cannot send: the upstream answers, and nothing of this envelope
  // is left to.
  '/send-proxy': {
    POST: { proxy: 'http://127.0.0.1:1', send: [] },
  },
}
