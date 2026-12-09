// One origin for a front end and its mock API. The routes this file declares
// are answered here; every other path is forwarded to the front end's own dev
// server, so the page and the API share an origin and the browser never makes
// a cross-origin call. A route forwards by answering { proxy: URL } in place
// of an envelope.
//
// Where the dev server is depends on where liar runs, not on the API being
// mocked, so it is an external variable rather than a constant:
//
//   liar serve --var frontend=http://localhost:5173
//   liar serve --var frontend=http://frontend:5173   # from another container
//
// An https dev server with its own self-signed certificate works as it is:
// liar does not verify the upstream's certificate.
local frontend = std.extVar('frontend');

// Routing alone decides what is forwarded. /{rest...} is the least specific
// pattern there is, so any route declared beside it wins, and it needs at
// least one segment, which is why '/' is listed on its own. A pattern answers
// only the methods it names, so the comprehension names every method the
// front end's server could be sent.
local forward = { [method]: { proxy: frontend } for method in ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] };

{
  '/api/posts': { GET: { body: [{ id: 1, title: 'Hello from the mock' }] } },

  '/': forward,
  '/{rest...}': forward,
}
