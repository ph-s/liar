# /_liar/store over examples/crud/: the stored data read, written to by the
# routes, and reset. One server serves the whole file, so the requests below
# depend on running in order.

# ── the data as it starts, marked as liar's own answer
GET {{host}}/_liar/store

HTTP 200
[Asserts]
header "Liar" == "store"
header "Content-Type" == "application/json"
jsonpath "$.tasks['1'].title" == "Write the router"
jsonpath "$.tasks['2'].id" == 2


# ── a create mints 3; deleting it does not free the id for the next create
POST {{host}}/tasks
{ "title": "Ship it" }

HTTP 201
[Asserts]
jsonpath "$.id" == 3


DELETE {{host}}/tasks/3

HTTP 204


POST {{host}}/tasks
{ "title": "Ship it again" }

HTTP 201
[Asserts]
jsonpath "$.id" == 4


# ── the dump shows what the routes wrote, records in key order
GET {{host}}/_liar/store

HTTP 200
[Asserts]
jsonpath "$.tasks['4'].title" == "Ship it again"
jsonpath "$.tasks['3']" not exists
body matches /"1":.*"2":.*"4":/


# ── a reset answers the initial data, and the routes see it
DELETE {{host}}/_liar/store

HTTP 200
[Asserts]
header "Liar" == "store"
jsonpath "$.tasks['4']" not exists
jsonpath "$.tasks['1'].title" == "Write the router"


GET {{host}}/tasks

HTTP 200
[Asserts]
jsonpath "$.total" == 2


# ── and the ids start over with it
POST {{host}}/tasks
{ "title": "Ship it" }

HTTP 201
[Asserts]
jsonpath "$.id" == 3


# ── any other method is liar's 405, naming the ones it answers
PUT {{host}}/_liar/store
{}

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
header "Allow" == "DELETE, GET, HEAD"


# ── another path under the prefix is liar's 404, whatever the router declares
GET {{host}}/_liar/reset

HTTP 404
[Asserts]
header "Liar" == "not-found"
jsonpath "$.nearest[0]" == "/_liar/store"
