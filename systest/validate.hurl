# examples/validate/: the mock judging what the frontend sends. The subject is
# the pair of layers: `schema` is liar's own validator, reached from the
# route through std.native('validate'), so the messages below are the
# library's verbatim; `rules` is what only a backend holding the catalogue can
# say. Every response here is the liar file's own, so none carries a Liar
# marker.

# ── GET /products : the catalogue an order is judged against
GET {{host}}/products

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$" count == 3
jsonpath "$[0].sku" == "SKU-1001"


# ── POST /orders : an order that holds: 2 lamps at 3450 is 6900
POST {{host}}/orders
Content-Type: application/json
{
  "userId": 1,
  "lines": [{ "sku": "SKU-1003", "qty": 2 }],
  "total": 6900
}

HTTP 201
[Asserts]
header "Liar" not exists
jsonpath "$.accepted" == true
jsonpath "$.totalCents" == 6900


# ── The schema layer: a missing field and a wrong type, each named by where it
#    is in the *instance*: the library reports a schema keyword path, and the
#    walk in internal/validate is what turns that into $.lines[0].qty
POST {{host}}/orders
Content-Type: application/json
{
  "lines": [{ "sku": "SKU-1003", "qty": "two" }],
  "total": 6900
}

HTTP 400
[Asserts]
jsonpath "$.schema" count == 2
jsonpath "$.schema" contains "$: required: missing properties: [\"userId\"]"
jsonpath "$.schema" contains "$.lines[0].qty: type: two has type \"string\", want \"integer\""
jsonpath "$.rules" count == 0


# ── The schema layer: a field the contract does not have
POST {{host}}/orders
Content-Type: application/json
{
  "userId": 1,
  "lines": [{ "sku": "SKU-1003", "qty": 2 }],
  "total": 6900,
  "discountCode": "SPRING"
}

HTTP 400
[Asserts]
jsonpath "$.schema" contains "$: unexpected additional properties [\"discountCode\"]"


# ── The rules layer, and the whole point of the example: a perfectly valid
#    instance of schema/order.json that this shop still cannot accept. Note
#    `schema` is empty: a client-side validator would have let this through.
POST {{host}}/orders
Content-Type: application/json
{
  "userId": 1,
  "lines": [{ "sku": "SKU-9999", "qty": 99 }],
  "total": 1
}

HTTP 400
[Asserts]
jsonpath "$.schema" count == 0
jsonpath "$.rules" count == 1
jsonpath "$.rules" contains "lines[0]: SKU-9999 is not in the catalogue"


# ── Two rules at once: more than we hold, and a total the lines do not come to
POST {{host}}/orders
Content-Type: application/json
{
  "userId": 1,
  "lines": [{ "sku": "SKU-1002", "qty": 5 }],
  "total": 1
}

HTTP 400
[Asserts]
jsonpath "$.schema" count == 0
jsonpath "$.rules" count == 2
jsonpath "$.rules" contains "lines[0]: 5 of SKU-1002 ordered, 2 in stock"
jsonpath "$.rules" contains "total is 1, the lines come to 240000"


# ── A body with no JSON content type is a string, not an object: the shape
#    check says so instead of the evaluation blowing up
POST {{host}}/orders
Content-Type: text/plain
`whatever`

HTTP 400
[Asserts]
jsonpath "$.schema" contains "$: type: whatever has type \"string\", want \"object\""
