# examples/auth-bearer/: opaque Bearer tokens and scopes. The subject is the
# 401-vs-403 split: 401 is "who are you", 403 is "I know, and no". Every 401
# and 403 is the router's own, with no Liar marker. The last block is liar's own
# 405, marked, for contrast with the router's 403s.

# ── GET /health : public
GET {{host}}/health

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.ok" == true


# ── GET /tokens : one token per scope level
GET {{host}}/tokens

HTTP 200
[Asserts]
jsonpath "$" count == 3


# ── GET /orders with no token : 401, RFC 6750 challenge
GET {{host}}/orders

HTTP 401
[Asserts]
header "Liar" not exists
header "WWW-Authenticate" == "Bearer realm=\"liar\""
jsonpath "$.error" == "invalid_request"


# ── GET /orders with an unknown token : 401 invalid_token
GET {{host}}/orders
Authorization: Bearer t_unknown

HTTP 401
[Asserts]
header "Liar" not exists
header "WWW-Authenticate" contains "error=\"invalid_token\""
jsonpath "$.error" == "invalid_token"


# ── GET /orders with a read token : 200, the token has orders:read
GET {{host}}/orders
Authorization: Bearer t_alice_ro

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.principal" == "alice"
jsonpath "$.orders" count == 2


# ── POST /orders with the same read token : 403, not 401: the token is valid,
#    it just lacks orders:write. This is the whole point of the example.
POST {{host}}/orders
Authorization: Bearer t_alice_ro

HTTP 403
[Asserts]
header "Liar" not exists
header "WWW-Authenticate" contains "error=\"insufficient_scope\""
jsonpath "$.error" == "insufficient_scope"
jsonpath "$.scope" == "orders:write"


# ── POST /orders with a read-write token : 201 and a Location
POST {{host}}/orders
Authorization: Bearer t_bob_rw

HTTP 201
[Asserts]
header "Liar" not exists
header "Location" == "/orders/ord_3003"
jsonpath "$.id" == "ord_3003"
jsonpath "$.created_by" == "bob"


# ── and nothing was kept: the route returns no store, so the list is unchanged
GET {{host}}/orders
Authorization: Bearer t_bob_rw

HTTP 200
[Asserts]
jsonpath "$.orders" count == 2
jsonpath "$.orders[*].id" not includes "ord_3003"


# ── GET /admin/stats with a read token : 403, missing the admin scope
GET {{host}}/admin/stats
Authorization: Bearer t_alice_ro

HTTP 403
[Asserts]
jsonpath "$.scope" == "admin"


# ── GET /admin/stats with the admin token : 200
GET {{host}}/admin/stats
Authorization: Bearer t_root_admin

HTTP 200
[Asserts]
jsonpath "$.principal" == "root"


# ── DELETE /orders : the path exists, the method does not: liar's own
#    405, marked, in contrast with the 403s above
DELETE {{host}}/orders

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
header "Allow" == "GET, HEAD, POST"
