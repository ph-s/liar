# examples/minimal/: the target output for `liar init` and the file the
# "teaches by being read" bet rests on. Every route it declares, asserted,
# with the answers liar/api.libsonnet gives: a missing row's 404 and the 400
# for a ?limit= or ?offset= that is not an integer.

# ── static route: the value is not a function, served as-is
GET {{host}}/health

HTTP 200
[Asserts]
jsonpath "$.ok" == true


# ── dynamic route: the imported dataset, paginated with defaults
GET {{host}}/users

HTTP 200
[Asserts]
jsonpath "$.total" == 3
jsonpath "$.limit" == 20
jsonpath "$.offset" == 0
jsonpath "$.items" count == 3
jsonpath "$.items[0].name" == "Alice Archer"


# ── the same route, paginated by query params
GET {{host}}/users
[Query]
limit: 1
offset: 1

HTTP 200
[Asserts]
jsonpath "$.limit" == 1
jsonpath "$.offset" == 1
jsonpath "$.items" count == 1
jsonpath "$.items[0].name" == "Bob Baker"


# ── path param resolves to a record
GET {{host}}/users/2

HTTP 200
[Asserts]
jsonpath "$.id" == 2
jsonpath "$.name" == "Bob Baker"


# ── a non-numeric id reaches the route's own 404, not a std.parseInt trace
GET {{host}}/users/abc

HTTP 404
[Asserts]
header "Liar" not exists
header "Content-Type" == "application/problem+json"
jsonpath "$.type" == "about:blank"
jsonpath "$.title" == "Not Found"
jsonpath "$.status" == 404
jsonpath "$.detail" == "not found"
jsonpath "$.id" == "abc"


# ── a numeric id with no record: api.one's 404
GET {{host}}/users/99

HTTP 404
[Asserts]
header "Liar" not exists
jsonpath "$.detail" == "not found"
jsonpath "$.id" == "99"


# ── a ?limit= that is not an integer is the route's own 400, naming it
GET {{host}}/users?limit=abc

HTTP 400
[Asserts]
header "Liar" not exists
header "Content-Type" == "application/problem+json"
jsonpath "$.title" == "Bad Request"
jsonpath "$.status" == 400
jsonpath "$.detail" == "?limit=\"abc\" is not an integer"
jsonpath "$.param" == "limit"


# ── and so is an ?offset= that is not one
GET {{host}}/users?offset=1.5

HTTP 400
[Asserts]
header "Liar" not exists
jsonpath "$.detail" == "?offset=\"1.5\" is not an integer"
jsonpath "$.param" == "offset"


# ── literal /users/me beats param /users/{id}
GET {{host}}/users/me

HTTP 200
[Asserts]
jsonpath "$.id" == 1
jsonpath "$.name" == "Alice Archer"


# ── unmatched path: liar's own 404, and no pattern is near it
GET {{host}}/ghost

HTTP 404
[Asserts]
header "Liar" == "not-found"
header "Content-Type" == "application/problem+json"
jsonpath "$.type" == "about:blank"
jsonpath "$.title" == "Not Found"
jsonpath "$.status" == 404
jsonpath "$.detail" == "no route matches GET /ghost"
jsonpath "$.nearest" count == 0


# ── a prefix the mock does not serve: the 404 names the patterns nearest the
#    path, closest first: /users one segment away, then the two a segment
#    further, in the order the route table tries them
GET {{host}}/api/users

HTTP 404
[Asserts]
header "Liar" == "not-found"
jsonpath "$.detail" == "no route matches GET /api/users"
jsonpath "$.nearest" count == 3
jsonpath "$.nearest[0]" == "/users"
jsonpath "$.nearest[1]" == "/users/me"
jsonpath "$.nearest[2]" == "/users/{id}"


# ── a method the route does not declare: liar's own 405, and Allow names
#    the methods it does, HEAD included because the route declares GET
DELETE {{host}}/health

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
header "Allow" == "GET, HEAD"
header "Content-Type" == "application/problem+json"
jsonpath "$.title" == "Method Not Allowed"
jsonpath "$.status" == 405
