// Asserting what a frontend sends: the mock as the double in a component test.
//
// A component test drives one component through its own interface and stands
// a double in for what it calls. Here the component is the page at /, and this
// file is the double for its API. It answers as the API would, and it also
// holds every order the page sends to the contract, with a Jsonnet `assert`
// for each thing the page must get right:
//
//   header  an Idempotency-Key, so a retried order is not placed twice
//   shape   the body against a JSON Schema: JSON, the three fields, no other
//   value   the total in integer cents, and the price this mock quoted
//
// An assert that does not hold rejects the request with http.reject, so the
// page gets a 500 rather than an answer it might handle quietly, and the test
// driving the page fails. The body names what was wrong, and so do
// `liar serve -v` and the MCP `log` tool. The 500 is marked Liar: rejected: the
// page sent what it must not. Fix the page, not the assert. A 500 marked
// config-error would mean this file is broken.
//
// In CI, serve it with --strict. The first request rejected is still answered
// as that 500, and then liar shuts down with exit status 5 and the message on
// standard error, so the job fails even if the page handled the 500 quietly:
//
//   liar serve -q --strict --port 0 2> serve.log &
//
//   liar serve      and open http://localhost:8080/ to order from the page
//
//   curl -sX POST localhost:8080/api/orders -H 'Content-Type: application/json' \
//     -H 'Idempotency-Key: 7f3c' -d '{"sku": "LAMP-1", "qty": 2, "totalCents": 2500}'
//
// answers 201. Send "totalCents": 25, or leave out the key, to see an assert
// reject it.
//
// The same file is the double for a component on the other side of a call:
// one that takes a payment and is told later, by a webhook, that it went
// through. /api/payments answers 202 at once, as pending, and once that answer
// is written, `send` posts payment.succeeded to the callbackUrl the request
// named. The test reads what the component did with it.
//
//   curl -sX POST localhost:8080/api/payments -H 'Content-Type: application/json' \
//     -d '{"amountCents": 2500, "callbackUrl": "http://localhost:3000/webhooks"}'
//
// answers 202, and a moment later the component listening on port 3000 gets
// the webhook. liar sends only to loopback unless told otherwise: where the
// component is another host, as in a compose file, serve with
// --send-to app:3000.
local http = import 'liar/http.libsonnet';
local schema = import 'liar/schema.libsonnet';
local url = import 'liar/url.libsonnet';

local product = { sku: 'LAMP-1', name: 'Desk lamp', priceCents: 1250 };

local paymentSchema = {
  type: 'object',
  required: ['amountCents', 'callbackUrl'],
  additionalProperties: false,
  properties: {
    amountCents: { type: 'integer', minimum: 1 },
    callbackUrl: { type: 'string', pattern: '^https?://' },
  },
};

local orderSchema = {
  type: 'object',
  required: ['sku', 'qty', 'totalCents'],
  additionalProperties: false,
  properties: {
    sku: { type: 'string' },
    qty: { type: 'integer', minimum: 1 },
    totalCents: { type: 'integer' },
  },
};

{
  '/': {
    GET: {
      headers: { 'Content-Type': 'text/html; charset=utf-8' },
      body: importstr 'app/index.html',
    },
  },

  '/api/product': {
    GET: { body: product },
  },

  '/api/orders': {
    POST(req):
      local order = req.body;
      local violations = schema.validate(orderSchema, order);

      assert 'Idempotency-Key' in req.headers : http.reject('header Idempotency-Key: missing');
      assert violations == [] : http.reject('body: ' + std.join('; ', violations));
      // Only once the shape holds, so the arithmetic below meets numbers.
      assert order.sku == product.sku : http.reject('sku: %s is not %s' % [order.sku, product.sku]);
      assert order.totalCents == order.qty * product.priceCents :
             http.reject('totalCents: %d, but %d × %d is %d' % [
        order.totalCents,
        order.qty,
        product.priceCents,
        order.qty * product.priceCents,
      ]);

      { status: 201, body: { sku: order.sku, qty: order.qty, totalCents: order.totalCents } },
  },

  '/api/payments': {
    POST(req):
      local payment = req.body;
      local violations = schema.validate(paymentSchema, payment);
      assert violations == [] : http.reject('body: ' + std.join('; ', violations));
      // The pattern lets http:// through, a URL send cannot reach; say so here,
      // where the frontend's mistake is, rather than in send's own error.
      assert url.isHttp(payment.callbackUrl) :
             http.reject('callbackUrl: %s is not an absolute http or https URL' % payment.callbackUrl);
      // req.count numbers this route's requests, so each payment has an id of
      // its own and the same run gives the same ids.
      local id = 'pay_%d' % req.count.route;

      {
        status: 202,
        body: { id: id, status: 'pending' },
        send: [{
          url: payment.callbackUrl,
          headers: { 'Webhook-Id': 'evt_%d' % req.count.route },
          body: { type: 'payment.succeeded', data: { id: id, amountCents: payment.amountCents } },
          // As a provider settles a payment a moment after it answered.
          delay: 200,
        }],
      },
  },
}
