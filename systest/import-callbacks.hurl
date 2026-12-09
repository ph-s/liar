# What `liar import` writes for an operation's callbacks, served as it lands:
# testdata/openapi/callbacks/openapi.yaml, imported into an empty folder by run.sh. Each callback
# goes to the URL its runtime expression names, after a success, and reaches the listener
# run.sh starts for this suite, which keeps every request sent to it.

# ── a stateful create, its callback URL in the body
POST {{host}}/subscriptions
Content-Type: application/json
{ "topic": "orders", "callbackUrl": "{{listener}}/hooks" }

HTTP 201
[Asserts]
header "Liar" not exists
header "Location" == "/subscriptions/2"
jsonpath "$.id" == 2


# ── both callbacks reach the listener, by name: created from the request, then stored with
# the Location and the id the response answered
GET {{listener}}/_liar/store
[Options]
retry: 50
retry-interval: 100

HTTP 200
[Asserts]
jsonpath "$.received['0001'].method" == "POST"
jsonpath "$.received['0001'].path" == "/hooks/created"
jsonpath "$.received['0001'].body.kind" == "subscription.created"
jsonpath "$.received['0002'].method" == "PUT"
jsonpath "$.received['0002'].target" == "/hooks/subscriptions/2?id=2"
jsonpath "$.received['0003']" not exists


# ── a create that names no callback URL is answered all the same, and sends nothing
POST {{host}}/subscriptions
Content-Type: application/json
{ "topic": "orders" }

HTTP 201
[Asserts]
header "Liar" not exists


# ── a body the spec refuses sends nothing either
POST {{host}}/subscriptions
Content-Type: application/json
{ "callbackUrl": "{{listener}}/hooks" }

HTTP 422
[Asserts]
header "Liar" not exists


# ── a run sends each callback whose URL the request names: a header and the method, the
# request's own URL as a query value, and a path item's two operations
POST {{host}}/jobs/7/run?notify={{listener}}
X-Audit: {{listener}}

HTTP 202
[Asserts]
header "Liar" not exists
jsonpath "$.state" == "running"


# ── they arrive by callback name, then method, and nothing came of the two requests before
GET {{listener}}/_liar/store
[Options]
retry: 50
retry-interval: 100

HTTP 200
[Asserts]
jsonpath "$.received['0003'].method" == "NOTIFY"
jsonpath "$.received['0003'].path" == "/audit/POST"
jsonpath "$.received['0003'].body" == "job started"
jsonpath "$.received['0004'].method" == "POST"
jsonpath "$.received['0004'].target" startsWith "/echo?of=http://127.0.0.1:"
jsonpath "$.received['0004'].target" endsWith "/jobs/7/run?notify={{listener}}"
jsonpath "$.received['0005'].method" == "POST"
jsonpath "$.received['0005'].path" == "/jobs/7"
jsonpath "$.received['0005'].headers['X-Signature']" == "t=1,v1=abc"
jsonpath "$.received['0005'].body.percent" == 50
jsonpath "$.received['0006'].method" == "QUERY"
jsonpath "$.received['0006'].path" == "/jobs/7"
jsonpath "$.received['0006'].body.since" == 0
jsonpath "$.received['0007']" not exists
