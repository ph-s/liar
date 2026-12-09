# examples/auth-apikey/: a shared secret in a request header. The subject is
# the guard shape and the canonical-header trap: the client sends X-API-Key,
# the handler reads X-Api-Key, and Go's canonicalisation is what makes both
# spellings on the wire land in the same place. Every 401 here is the router
# file's own, so none carries a Liar marker.

# ── GET /health : public, static route
GET {{host}}/health

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.ok" == true


# ── GET /keys : the catalogue, so the accepted keys are copy-pasteable
GET {{host}}/keys

HTTP 200
[Asserts]
jsonpath "$" count == 2
jsonpath "$[0].key" == "k_live_alice"


# ── GET /orders with no key : the router's own 401, no marker
GET {{host}}/orders

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "missing API key"


# ── GET /orders with an unknown key : still the router's 401
GET {{host}}/orders
X-API-Key: k_live_nope

HTTP 401
[Asserts]
header "Liar" not exists
jsonpath "$.error" == "unknown API key"


# ── GET /orders with a known key : the guarded body, built only past the check
GET {{host}}/orders
X-API-Key: k_live_alice

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.principal" == "alice"
jsonpath "$.plan" == "pro"
jsonpath "$.orders" count == 2


# ── the header name is canonicalised : a lowercase spelling on the wire still
#    reaches req.headers['X-Api-Key'], so this authenticates as bob
GET {{host}}/orders
x-api-key: k_live_bob

HTTP 200
[Asserts]
jsonpath "$.principal" == "bob"
jsonpath "$.plan" == "free"


# ── POST /orders : the path exists, the method does not: this is liar's
#    own 405, marked, the contrast with every 401 above
POST {{host}}/orders

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
header "Allow" == "GET, HEAD"


# ── a path matching no route at all : liar's own 404
GET {{host}}/nope

HTTP 404
[Asserts]
header "Liar" == "not-found"
