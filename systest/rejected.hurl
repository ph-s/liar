# testdata/routers/rejected.jsonnet: a route that rejects a request on purpose,
# with http.reject, answers a 500 marked rejected whose body is Jsonnet's error,
# verbatim. A failed assert, an error with the same text, or a broken call stays
# config-error, and a 500 the route answers itself carries no marker. onError::
# shapes liar's 404 here, and never a rejection.

# ── the request the route accepts
GET {{host}}/assert-reject?ok=yes

HTTP 201
[Asserts]
header "Liar" not exists


# ── rejected in an assert
GET {{host}}/assert-reject

HTTP 500
[Asserts]
header "Liar" == "rejected"
header "Content-Type" == "text/plain; charset=utf-8"
body startsWith "RUNTIME ERROR: qty: must be positive\n"
body contains "rejected.jsonnet:"


# ── rejected in a check that routes share
GET {{host}}/helper-reject

HTTP 500
[Asserts]
header "Liar" == "rejected"
body startsWith "RUNTIME ERROR: header Idempotency-Key: missing\n"


# ── a failed assert with the same text is the file's mistake
GET {{host}}/assert

HTTP 500
[Asserts]
header "Liar" == "config-error"
body startsWith "RUNTIME ERROR: qty: must be positive\n"


# ── so is an error with the same text
GET {{host}}/error

HTTP 500
[Asserts]
header "Liar" == "config-error"
body startsWith "RUNTIME ERROR: qty: must be positive\n"


# ── and a rejection whose message is not a string
GET {{host}}/reject-not-a-string

HTTP 500
[Asserts]
header "Liar" == "config-error"
body startsWith "RUNTIME ERROR: std.native('http.reject'): message must be a string, got object\n"


# ── the route's own 500, the same bytes, has no marker
GET {{host}}/own-500

HTTP 500
[Asserts]
header "Liar" not exists
body == "RUNTIME ERROR: qty: must be positive\n"


# ── onError:: shapes liar's 404
GET {{host}}/nothing-here

HTTP 404
[Asserts]
header "Liar" == "not-found"
jsonpath "$.shaped" == true
