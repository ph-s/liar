// What the api combinators do not do, written by hand: each route is one row of
// the coverage table the writes are designed against.
local store = import 'liar/store.libsonnet';

{
  store:: {
    stock: { widget: { qty: 1 } },
    orders: {},
    tickets: {},
    settings: { current: { theme: 'light' } },
    counters: { hits: { n: 0 } },
    docs: { a: { v: 1, text: 'x' } },
  },

  // Create with a server-assigned id, a transformed body, a Location header, and
  // a second collection changed in the same write.
  '/orders': {
    POST(req):
      local item = req.body.item;
      local id = store.nextId('orders');
      if !(item in req.store.stock) then { status: 422, body: { 'error': 'unknown item' } }
      else if req.store.stock[item].qty < 1 then { status: 409, body: { 'error': 'out of stock' } }
      else
        local order = req.body { id: id, status: 'pending' };
        {
          status: 201,
          headers: { Location: '/orders/%d' % id },
          body: order,
          store: {
            orders: { [std.toString(id)]: order },
            stock: { [item]: req.store.stock[item] { qty: req.store.stock[item].qty - 1 } },
          },
        },
    GET(req): { body: store.rows('orders') },
  },

  // An action endpoint: reads the record, writes it back changed.
  '/orders/{id}/cancel': {
    POST(req):
      if !(req.path.id in req.store.orders) then { status: 404, body: { 'error': 'not found' } }
      else
        local order = req.store.orders[req.path.id] { status: 'cancelled' };
        { body: order, store: { orders: { [req.path.id]: order } } },
  },

  // A batch: many keys in one write, applied together.
  '/batch/tickets': {
    POST(req): {
      status: 201,
      body: { created: std.length(req.body) },
      store: { tickets: { [t.id]: t for t in req.body } },
    },
  },

  // A server-assigned id, minted from the snapshot by collection name. The
  // concurrency tests lean on it: two requests must never mint the same one.
  '/tickets': {
    POST(req):
      local id = store.nextId('tickets');
      { status: 201, body: { id: id }, store: { tickets: { [std.toString(id)]: { id: id } } } },
    GET(req): { body: { count: std.length(std.objectFields(req.store.tickets)) } },
  },

  // A singleton: one record under a fixed key.
  '/settings': {
    GET(req): { body: req.store.settings.current },
    PUT(req): { body: req.body, store: { settings: { current: req.body } } },
  },

  // A GET with a side effect: a counter, for "fail twice, then succeed".
  '/hits': {
    GET(req):
      local n = req.store.counters.hits.n + 1;
      if n <= 2 then { status: 503, body: { n: n }, store: { counters: { hits: { n: n } } } }
      else { body: { n: n }, store: { counters: { hits: { n: n } } } },
  },

  // A write that answers with its own number, so a retried commit that took a
  // second number would show as a gap.
  '/hits-counted': {
    POST(req):
      local n = req.store.counters.hits.n + 1;
      { body: { route: req.count.route }, store: { counters: { hits: { n: n } } } },
  },

  // A conditional write: the version the client read must still be current.
  '/docs/{id}': {
    PUT(req):
      local cur = req.store.docs[req.path.id];
      if req.headers['If-Match'] != std.toString(cur.v) then { status: 412, body: { 'error': 'stale' } }
      else
        local next = cur { v: cur.v + 1, text: req.body.text };
        { body: next, store: { docs: { [req.path.id]: next } } },
  },

  // A write whose response then fails to render: nothing may be committed.
  '/bad-render': {
    POST: {
      headers: { 'Content-Type': 'text/plain' },
      body: { not: 'a string' },
      store: { counters: { hits: { n: 99 } } },
    },
  },
  // The native itself, called with nothing attached.
  '/direct': { GET(req): { body: std.native('store')('settings') } },
  '/unknown-collection': { POST: { body: {}, store: { nope: { a: 1 } } } },
  '/bad-shape': { POST: { body: {}, store: [1] } },
  '/bad-collection-shape': { POST: { body: {}, store: { counters: [1] } } },
  '/with-proxy': { POST: { proxy: 'http://localhost:1', store: {} } },
}
