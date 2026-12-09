# examples/static-status/: every status code as its own route, and every route
# a literal envelope. Nothing in the file is a function: the table is
# built by an object comprehension over the data, but a route value is never a
# function, so no request is ever read. examples/status/ is the version that
# inspects the request; this is the same surface built without one.

# ── GET /status : the index, the whole list served as-is
GET {{host}}/status

HTTP 200
[Asserts]
header "Content-Type" == "application/json"
header "Liar" not exists
jsonpath "$" count == 21
jsonpath "$[0].code" == 200


# ── GET /status/200 : a real 200, body carrying the three representations a
#    client normally negotiates for
GET {{host}}/status/200

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$['application/json'].code" == 200
jsonpath "$['application/json'].text" == "OK"
jsonpath "$['text/plain']" == "200 OK"
jsonpath "$['text/html']" contains "<h1>200 OK</h1>"


# ── GET /status/404 : a real 404, from the liar file, so no Liar
GET {{host}}/status/404

HTTP 404
[Asserts]
header "Liar" not exists
jsonpath "$['application/json'].code" == 404
jsonpath "$['text/plain']" == "404 Not Found"


# ── GET /status/204 : "No Content" fits no body: bodiless, no Content-Type
GET {{host}}/status/204

HTTP 204
[Asserts]
header "Content-Type" not exists
bytes count == 0


# ── GET /status/302 : status plus Location is a redirect, no feature needed
GET {{host}}/status/302

HTTP 302
[Asserts]
header "Location" == "/status/200"
header "Liar" not exists


# ── GET /status/401 : the header that code implies, straight from the data
GET {{host}}/status/401

HTTP 401
[Asserts]
header "WWW-Authenticate" == "Bearer"


# ── GET /status/503 : Retry-After, same mechanism
GET {{host}}/status/503

HTTP 503
[Asserts]
header "Retry-After" == "5"


# ── an undeclared code has no route at all, so this is liar's own 404:
#    the marked one. (In examples/status/ the same URL is the mock's 404,
#    because there the dataset is consulted at request time.)
GET {{host}}/status/999

HTTP 404
[Asserts]
header "Liar" == "not-found"
