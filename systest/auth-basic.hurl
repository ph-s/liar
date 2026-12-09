# examples/auth-basic/: HTTP Basic (RFC 7617). The subject is decoding a
# credential with std.base64Decode without a malformed header becoming a 500,
# and the WWW-Authenticate challenge on every 401. All 401s are the router's
# own, with no Liar marker.

# ── GET /health : public
GET {{host}}/health

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.ok" == true


# ── GET /whoami with no credential : 401 carrying the challenge
GET {{host}}/whoami

HTTP 401
[Asserts]
header "Liar" not exists
header "WWW-Authenticate" == "Basic realm=\"liar\", charset=\"UTF-8\""
jsonpath "$.error" == "authentication required"


# ── a garbage base64 credential : a clean 401, NOT a Jsonnet stack trace:
#    lib/auth.libsonnet checks the shape before it calls std.base64Decode
GET {{host}}/whoami
Authorization: Basic !!!!

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "credential is not valid base64"


# ── the wrong scheme word : 401, scheme match is case-insensitive but this is
#    not Basic at all
GET {{host}}/whoami
Authorization: Bearer abc123

HTTP 401
[Asserts]
jsonpath "$.error" == "not an HTTP Basic credential"


# ── alice:s3cret, base64 YWxpY2U6czNjcmV0 : authenticated
GET {{host}}/whoami
Authorization: Basic YWxpY2U6czNjcmV0

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.user" == "alice"
jsonpath "$.name" == "Alice Archer"


# ── bob's password contains a colon (b4ker:2024) : the decode splits on the
#    FIRST colon only, so the password survives intact. base64 of
#    "bob:b4ker:2024" is Ym9iOmI0a2VyOjIwMjQ=
GET {{host}}/whoami
Authorization: Basic Ym9iOmI0a2VyOjIwMjQ=

HTTP 200
[Asserts]
jsonpath "$.user" == "bob"


# ── a valid username with the wrong password : 401
GET {{host}}/whoami
Authorization: Basic YWxpY2U6d3Jvbmc=

HTTP 401
[Asserts]
header "WWW-Authenticate" exists
jsonpath "$.error" == "invalid username or password"


# ── GET /orders, authenticated : the guarded body
GET {{host}}/orders
Authorization: Basic YWxpY2U6czNjcmV0

HTTP 200
[Asserts]
jsonpath "$.user" == "alice"
jsonpath "$.orders" count == 2


# ── POST /orders : liar's own 405, marked
POST {{host}}/orders

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
