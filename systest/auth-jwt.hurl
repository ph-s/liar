# examples/auth-jwt/: JWTs verified with liar/jwt.libsonnet: the HS256
# signature against the shared secret, exp and nbf against the mock's clock
# (the default, 2025-04-01T12:34:56Z), then iss, aud and the route's scope.
# Every failure before the scope is a 401; a missing scope is a 403. Every 401
# and 403 is the router's own, with no Liar marker. The tokens are the ones
# GET /tokens serves, captured by position.

# ── GET /health : public
GET {{host}}/health

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.ok" == true


# ── GET /tokens : the six sample tokens, each tagged
GET {{host}}/tokens

HTTP 200
[Captures]
valid: jsonpath "$[0].token"
expired: jsonpath "$[1].token"
early: jsonpath "$[2].token"
forged: jsonpath "$[3].token"
billing: jsonpath "$[4].token"
profile: jsonpath "$[5].token"
[Asserts]
jsonpath "$" count == 6
jsonpath "$[0].demonstrates" startsWith "valid"
jsonpath "$[1].demonstrates" startsWith "expired"
jsonpath "$[2].demonstrates" startsWith "not yet valid"
jsonpath "$[3].demonstrates" startsWith "wrong signature"
jsonpath "$[4].demonstrates" startsWith "wrong audience"
jsonpath "$[5].demonstrates" startsWith "insufficient scope"


# ── GET /orders with no token : 401, a challenge with no error code
GET {{host}}/orders

HTTP 401
[Asserts]
header "Liar" not exists
header "WWW-Authenticate" == "Bearer realm=\"orders\""
jsonpath "$.error" == "invalid_request"
jsonpath "$.error_description" == "no bearer token"


# ── the valid token : passes every check
GET {{host}}/orders
Authorization: Bearer {{valid}}

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.principal" == "alice"
jsonpath "$.name" == "Alice Archer"
jsonpath "$.orders" count == 2


# ── the expired token : exp is an hour before the clock → 401, and the
#    reason names both instants
GET {{host}}/orders
Authorization: Bearer {{expired}}

HTTP 401
[Asserts]
header "Liar" not exists
header "WWW-Authenticate" contains "error=\"invalid_token\""
jsonpath "$.error" == "invalid_token"
jsonpath "$.error_description" == "expired at 2025-04-01T11:34:56Z; the mock's clock reads 2025-04-01T12:34:56Z"


# ── the not-yet-valid token : nbf is an hour after the clock → 401
GET {{host}}/orders
Authorization: Bearer {{early}}

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "invalid_token"
jsonpath "$.error_description" == "not valid before 2025-04-01T13:34:56Z; the mock's clock reads 2025-04-01T12:34:56Z; to use the machine's time when liar started, serve with --clock start or LIAR_CLOCK=start"


# ── the same claims signed with another secret : the signature is checked → 401
GET {{host}}/orders
Authorization: Bearer {{forged}}

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "invalid_token"
jsonpath "$.error_description" == "bad signature"


# ── the valid token with a character added to its signature → 401
GET {{host}}/orders
Authorization: Bearer {{valid}}x

HTTP 401
[Asserts]
jsonpath "$.error_description" == "bad signature"


# ── wrong audience : signed and in its window, but for billing-api → 401
GET {{host}}/orders
Authorization: Bearer {{billing}}

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "invalid_token"
jsonpath "$.error_description" == "wrong audience"


# ── insufficient scope : a token that verifies, without orders:read → 403,
#    not 401
GET {{host}}/orders
Authorization: Bearer {{profile}}

HTTP 403
[Asserts]
header "Liar" not exists
header "WWW-Authenticate" contains "error=\"insufficient_scope\""
jsonpath "$.error" == "insufficient_scope"
jsonpath "$.error_description" == "the token lacks the orders:read scope"


# ── the same token on /whoami, which needs no scope : 200 and its claims
GET {{host}}/whoami
Authorization: Bearer {{profile}}

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.sub" == "bob"
jsonpath "$.scope" == "profile"
jsonpath "$.aud" == "orders-api"


# ── a string that is not a JWT at all : a clean 401, not a Jsonnet error
GET {{host}}/orders
Authorization: Bearer notatoken

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error_description" == "malformed token: want three dot-separated parts, got 1"


# ── three parts but the segments are not base64url : still a clean 401
GET {{host}}/whoami
Authorization: Bearer !!!.!!!.sig

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "invalid_token"
jsonpath "$.error_description" == "malformed token: the header is not unpadded base64url"


# ── an unsigned token, alg "none", is refused however good its claims
GET {{host}}/whoami
Authorization: Bearer eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJhdWQiOiJvcmRlcnMtYXBpIiwiaXNzIjoiaHR0cHM6Ly9hdXRoLmV4YW1wbGUuY29tIiwic3ViIjoiYWxpY2UifQ.

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error_description" == "alg \"none\": the token is unsigned"


# ── POST /orders : liar's own 405, marked
POST {{host}}/orders

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
