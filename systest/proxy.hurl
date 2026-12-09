# examples/proxy/: a mocked route answered here, everything else forwarded.
# run.sh points frontend at a second liar serving examples/minimal over --tls,
# a certificate nobody trusts, the way a dev server's is.

# ── a route the liar file declares answers itself, unmarked
GET {{host}}/api/posts

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$[0].title" == "Hello from the mock"


# ── any other path goes to the upstream and comes back marked
GET {{host}}/health

HTTP 200
[Asserts]
header "Liar" == "proxied"
jsonpath "$.ok" == true


# ── the path and its parameters reach the upstream as sent
GET {{host}}/users/2

HTTP 200
[Asserts]
header "Liar" == "proxied"
jsonpath "$.id" == 2


# ── the query too
GET {{host}}/users
[Query]
limit: 1

HTTP 200
[Asserts]
header "Liar" == "proxied"
jsonpath "$.items" count == 1


# ── the upstream's own error is its answer, not this mock's 404
GET {{host}}/nope

HTTP 404
[Asserts]
header "Liar" == "proxied"
header "Content-Type" == "application/problem+json"
jsonpath "$.detail" == "no route matches GET /nope"


# ── the method is forwarded as well: the upstream declares no POST /users
POST {{host}}/users
{"name": "x"}

HTTP 405
[Asserts]
header "Liar" == "proxied"
header "Allow" == "GET, HEAD"


# ── a forward written as a value, not a function, never reads the body: one that is not
#    UTF-8 reaches the upstream, which answers it, where a route given the body refuses it
#    with a 400 of liar's own
POST {{host}}/users
Content-Type: application/octet-stream
base64,//79AAEC;

HTTP 405
[Asserts]
header "Liar" == "proxied"
header "Allow" == "GET, HEAD"
