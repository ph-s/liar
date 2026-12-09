# examples/component-test/: the mock as the double in a component test. The
# subject is the asserts: an order that holds is the route's own 201; each one
# that breaks the contract is rejected at an `assert` with http.reject, as a 500
# marked rejected, not config-error, whose body is Jsonnet's error, naming what
# the page got wrong. A payment is
# answered 202 and then settled by a webhook to the callbackUrl it named, which
# here is the listener systest/run.sh starts for this suite.

# ── GET / : the page under test, served by the mock on the same origin
GET {{host}}/

HTTP 200
[Asserts]
header "Content-Type" == "text/html; charset=utf-8"
body contains "fetch('/api/orders'"


# ── GET /api/product : what the page reads its price from
GET {{host}}/api/product

HTTP 200
[Asserts]
jsonpath "$.priceCents" == 1250


# ── POST /api/orders : an order that holds: 2 at 1250 is 2500
POST {{host}}/api/orders
Content-Type: application/json
Idempotency-Key: 7f3c
{ "sku": "LAMP-1", "qty": 2, "totalCents": 2500 }

HTTP 201
[Asserts]
header "Liar" not exists
jsonpath "$.totalCents" == 2500


# ── header: no Idempotency-Key
POST {{host}}/api/orders
Content-Type: application/json
{ "sku": "LAMP-1", "qty": 2, "totalCents": 2500 }

HTTP 500
[Asserts]
header "Liar" == "rejected"
body startsWith "RUNTIME ERROR: header Idempotency-Key: missing\n"


# ── shape: a misspelt field and a quantity sent as a string, every violation named
POST {{host}}/api/orders
Content-Type: application/json
Idempotency-Key: 7f3c
{ "sku": "LAMP-1", "qty": "2", "total": 2500 }

HTTP 500
[Asserts]
header "Liar" == "rejected"
body contains "$: required: missing properties: [\"totalCents\"]"
body contains "$: unexpected additional properties [\"total\"]"
body contains "$.qty: type: 2 has type \"string\", want \"integer\""


# ── shape: JSON sent without a JSON content type arrives as a string
POST {{host}}/api/orders
Content-Type: text/plain
Idempotency-Key: 7f3c
```
{"sku": "LAMP-1", "qty": 2, "totalCents": 2500}
```

HTTP 500
[Asserts]
header "Liar" == "rejected"
body contains "has type \"string\", want \"object\""


# ── value: a product this mock did not quote
POST {{host}}/api/orders
Content-Type: application/json
Idempotency-Key: 7f3c
{ "sku": "LAMP-2", "qty": 2, "totalCents": 2500 }

HTTP 500
[Asserts]
header "Liar" == "rejected"
body startsWith "RUNTIME ERROR: sku: LAMP-2 is not LAMP-1\n"


# ── value: a total in euros, not cents
POST {{host}}/api/orders
Content-Type: application/json
Idempotency-Key: 7f3c
{ "sku": "LAMP-1", "qty": 2, "totalCents": 25 }

HTTP 500
[Asserts]
header "Liar" == "rejected"
body startsWith "RUNTIME ERROR: totalCents: 25, but 2 × 1250 is 2500\n"


# ── POST /api/payments : answered at once, as pending
POST {{host}}/api/payments
Content-Type: application/json
{ "amountCents": 2500, "callbackUrl": "{{listener}}/webhooks/payments?source=liar" }

HTTP 202
[Asserts]
header "Liar" not exists
jsonpath "$.id" == "pay_1"
jsonpath "$.status" == "pending"


# ── the webhook reaches the listener this suite owns, once the 202 is written
# and the route's delay is over
GET {{listener}}/_liar/store
[Options]
retry: 50
retry-interval: 100

HTTP 200
[Asserts]
jsonpath "$.received['0002']" not exists
jsonpath "$.received['0001'].method" == "POST"
jsonpath "$.received['0001'].path" == "/webhooks/payments"
jsonpath "$.received['0001'].headers['Content-Type']" == "application/json"
jsonpath "$.received['0001'].headers['Webhook-Id']" == "evt_1"
jsonpath "$.received['0001'].headers['User-Agent']" == "liar"
jsonpath "$.received['0001'].body.type" == "payment.succeeded"
jsonpath "$.received['0001'].body.data.id" == "pay_1"
jsonpath "$.received['0001'].body.data.amountCents" == 2500


# ── shape: a payment with no callbackUrl is rejected at the assert, and sends nothing
POST {{host}}/api/payments
Content-Type: application/json
{ "amountCents": 2500 }

HTTP 500
[Asserts]
header "Liar" == "rejected"
body contains "$: required: missing properties: [\"callbackUrl\"]"


# ── shape: a callbackUrl the pattern lets through but send cannot reach is rejected at its assert
POST {{host}}/api/payments
Content-Type: application/json
{ "amountCents": 2500, "callbackUrl": "http://" }

HTTP 500
[Asserts]
header "Liar" == "rejected"
body contains "callbackUrl: http:// is not an absolute http or https URL"


# ── still only the one webhook
GET {{listener}}/_liar/store

HTTP 200
[Asserts]
jsonpath "$.received['0001'].body.data.id" == "pay_1"
jsonpath "$.received['0002']" not exists
