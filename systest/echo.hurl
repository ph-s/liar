# examples/echo/: an echo server: every path and method answers { req, now }, req being the
# request object the route was called with, its hidden store made visible.

# ── a GET echoes the request: the wildcard's capture, the target as sent, and the clock
GET {{host}}/users/7?tag=a&tag=b
Cookie: session=abc; theme=dark

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.req.method" == "GET"
jsonpath "$.req.route" == "/{rest...}"
jsonpath "$.req.path.rest" == "users/7"
jsonpath "$.req.target" == "/users/7?tag=a&tag=b"
jsonpath "$.req.scheme" == "http"
jsonpath "$.req.host" == "127.0.0.1"
jsonpath "$.req.body" == null
jsonpath "$.now" == "2025-04-01T12:34:56Z"


# ── query and headers: first value wins, the All forms keep every one
GET {{host}}/search?tag=a&tag=b
X-Trace: one
X-Trace: two

HTTP 200
[Asserts]
jsonpath "$.req.query.tag" == "a"
jsonpath "$.req.queryAll.tag" count == 2
jsonpath "$.req.queryAll.tag[1]" == "b"
jsonpath "$.req.headers['X-Trace']" == "one"
jsonpath "$.req.headersAll['X-Trace'][1]" == "two"


# ── a header's key is canonical, whatever case it was sent in
GET {{host}}/x
x-request-id: abc

HTTP 200
[Asserts]
jsonpath "$.req.headers['X-Request-Id']" == "abc"


# ── cookies by name
GET {{host}}/x
Cookie: session=abc; theme=dark

HTTP 200
[Asserts]
jsonpath "$.req.cookies.session" == "abc"
jsonpath "$.req.cookies.theme" == "dark"


# ── the hidden store is in the answer, empty since the file declares no store::
GET {{host}}/x

HTTP 200
[Asserts]
jsonpath "$.req.store" isCollection
jsonpath "$.req.store" isEmpty


# ── the root is its own route, since a wildcard needs a segment; a JSON body arrives parsed
POST {{host}}/
{"name": "Alice", "tags": ["x"]}

HTTP 200
[Asserts]
jsonpath "$.req.method" == "POST"
jsonpath "$.req.route" == "/"
jsonpath "$.req.path" isEmpty
jsonpath "$.req.body.name" == "Alice"
jsonpath "$.req.body.tags[0]" == "x"


# ── a body under any other Content-Type arrives as its text
PUT {{host}}/notes/1
Content-Type: text/plain
```
plain text
```

HTTP 200
[Asserts]
jsonpath "$.req.method" == "PUT"
jsonpath "$.req.body" == "plain text\n"


# ── req.count numbers the calls to one pattern under one method, from 1: no other block PATCHes
PATCH {{host}}/counted

HTTP 200
[Asserts]
jsonpath "$.req.count.method" == 1


PATCH {{host}}/counted/again

HTTP 200
[Asserts]
jsonpath "$.req.count.method" == 2


# ── DELETE echoes too
DELETE {{host}}/notes/1

HTTP 200
[Asserts]
jsonpath "$.req.method" == "DELETE"


# ── QUERY, a GET with a body: the body arrives parsed, counted as QUERY's own; no other block sends one
QUERY {{host}}/books
{"text": "dune"}

HTTP 200
[Asserts]
jsonpath "$.req.method" == "QUERY"
jsonpath "$.req.body.text" == "dune"
jsonpath "$.req.count.method" == 1


# ── a method the route does not declare is a 405, whose Allow names QUERY with the rest
PROPFIND {{host}}/x

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
header "Allow" == "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT, QUERY"


# ── HEAD is answered from GET, with no body
HEAD {{host}}/x

HTTP 200
[Asserts]
header "Content-Type" == "application/json"
bytes count == 0


# ── a plain OPTIONS reaches the route
OPTIONS {{host}}/x

HTTP 200
[Asserts]
jsonpath "$.req.method" == "OPTIONS"


# ── a CORS preflight does not: liar answers it before any route runs
OPTIONS {{host}}/x
Origin: http://localhost:5173
Access-Control-Request-Method: POST

HTTP 204
