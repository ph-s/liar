# What `liar import` writes for the OpenAPI 3.2 that 3.1 does not have, served as it lands:
# testdata/openapi/features32/openapi.yaml, imported into an empty folder by run.sh. Each
# answer is the route's, not liar's: none carries Liar.

# ── A querystring parameter: the whole query string, decoded as a form and checked
QUERY {{host}}/books?page=2&tag=sf&tag=fantasy
Content-Type: application/json
{"text": "dune"}

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$[0].isbn" isString


# ── page is an integer of at least 1, so 0 is the spec's 422
QUERY {{host}}/books?page=0
Content-Type: application/json
{"text": "dune"}

HTTP 422
[Asserts]
header "Liar" not exists
header "Content-Type" == "application/problem+json"
jsonpath "$.title" == "not a search"


# ── additionalOperations: each served under its own method name
PURGE {{host}}/books

HTTP 204
[Asserts]
header "Liar" not exists


LOCK {{host}}/books/9780441013593

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.locked" == true


# ── An example's dataValue seeds a record; its serializedValue beside it does not
GET {{host}}/books/9780547928227

HTTP 200
[Asserts]
jsonpath "$.title" == "The Hobbit"


GET {{host}}/books/0

HTTP 404


# ── itemSchema under text/event-stream is the whole event: three, each with its event, id and
# retry, and a Book as JSON in data, drawn from the contentSchema the event's alternative gives
GET {{host}}/events

HTTP 200
[Asserts]
header "Content-Type" == "text/event-stream"
header "Liar" not exists
body startsWith "event: changed\nid: id-"
body contains "\nretry: "
body contains "\ndata: {\"author\":"
body split "\n\n" count == 4


# ── itemSchema under application/json-seq: a record separator, a Book as JSON and a newline
GET {{host}}/seq

HTTP 200
[Asserts]
header "Content-Type" == "application/json-seq"
body startsWith "\u{1e}{\"author\":"
body split "\u{1e}" count == 4
body endsWith "}\n"


# ── neither multipart/mixed nor a text type whose items are not strings is streamed: each
# answers a body, as if there were no itemSchema, and the report says so
GET {{host}}/parts

HTTP 200
[Asserts]
header "Content-Type" == "multipart/mixed"
body == ""


GET {{host}}/counts

HTTP 200
[Asserts]
body == ""


# ── itemSchema under application/jsonl: a Book a line
GET {{host}}/feed

HTTP 200
[Asserts]
header "Content-Type" == "application/jsonl"
body split "\n" count == 4
body endsWith "}\n"


# ── itemSchema under any other type: text, one chunk after another
GET {{host}}/log

HTTP 200
[Asserts]
header "Content-Type" == "text/plain"
body matches /^((checked out|returned)\n){3}$/


# ── A discriminator's defaultMapping: an unmapped format is an OtherEdition, held to its schema
POST {{host}}/editions
Content-Type: application/json
{"format": "ebook", "note": "signed"}

HTTP 201
[Asserts]
jsonpath "$.note" == "signed"
jsonpath "$.pages" not exists


POST {{host}}/editions
Content-Type: application/json
{"format": "ebook"}

HTTP 422
[Asserts]
header "Liar" not exists


# ── a mapped one is held to its own alternative
POST {{host}}/editions
Content-Type: application/json
{"format": "paper", "pages": 3}

HTTP 201
[Asserts]
jsonpath "$.pages" == 3
