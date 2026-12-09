// Routes that impersonate liar's own error responses byte-for-byte. Each
// is a legitimate mock of a failing backend; the only thing that tells it from
// the real liar response is the absence of Liar.
{
  // Byte-identical to the server's own 404 for GET /ghost.
  '/fake-not-found': {
    GET: {
      status: 404,
      headers: { 'Content-Type': 'application/problem+json' },
      body: { type: 'about:blank', title: 'Not Found', status: 404, detail: 'no route matches GET /ghost', nearest: [] },
    },
  },

  // Same shape as a verbatim Jsonnet 500: text/plain, body opens with
  // "RUNTIME ERROR:". Only Liar tells it from the real one.
  '/fake-config-error': {
    GET: {
      status: 500,
      headers: { 'Content-Type': 'text/plain; charset=utf-8' },
      body: "RUNTIME ERROR: the backend blew up\n\tservice.rb:42:in `charge'\n",
    },
  },

  // Declares Liar itself: a config error naming the header, the way a
  // declared Content-Length already is.
  '/declares-marker': {
    GET: {
      headers: { Liar: 'not-found' },
      body: { ok: true },
    },
  },

  // HTTP names have no case, so the lower-case spelling is the same header.
  '/declares-marker-lowercase': {
    GET: {
      headers: { liar: 'not-found' },
      body: { ok: true },
    },
  },
}
