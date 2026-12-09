# What `liar import` writes for run 7's order spec: testdata/openapi/orders/openapi.yaml,
# imported into an empty folder by run.sh. A list's wrapper echoes the page its limit and
# offset asked for, else their defaults; a declared error answers a code named for its status
# and the spec's description of it, and liar's own errors the same code with liar's message.

# ── No limit or offset asked for: the spec's defaults, 20 and 0
GET {{host}}/orders

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.limit" == 20
jsonpath "$.offset" == 0
jsonpath "$.total" == 1


# ── The limit and offset asked for, past the last record
GET {{host}}/orders?limit=7&offset=3

HTTP 200
[Asserts]
jsonpath "$.limit" == 7
jsonpath "$.offset" == 3
jsonpath "$.items" count == 0


# ── A stateless list pages the same way
GET {{host}}/customers?limit=5

HTTP 200
[Asserts]
jsonpath "$.limit" == 5
jsonpath "$.offset" == 0


# ── A record that is not there: the spec's 404, in its own words
GET {{host}}/orders/9

HTTP 404
[Asserts]
header "Liar" not exists
jsonpath "$.code" == "not_found"
jsonpath "$.message" == "No order has this id."


# ── A body that breaks OrderCreate: the spec's 400
POST {{host}}/orders
Content-Type: application/json
```
{"customer_id": 1}
```

HTTP 400
[Asserts]
jsonpath "$.code" == "bad_request"
jsonpath "$.message" == "The body is not valid JSON, or breaks `OrderCreate`."


# ── The 422 only Prefer reaches, until refuse returns it
POST {{host}}/orders
Content-Type: application/json
Prefer: code=422
```
{"customer_id": 1, "lines": [{"product_id": 1, "quantity": 1}]}
```

HTTP 422
[Asserts]
jsonpath "$.code" == "unprocessable_content"
jsonpath "$.message" == "The body names a customer or a product that does not exist."


# ── A path the spec does not have: liar's own 404, with liar's message
GET {{host}}/gadgets

HTTP 404
[Asserts]
header "Liar" == "not-found"
jsonpath "$.code" == "not_found"
jsonpath "$.message" == "no route matches GET /gadgets"
