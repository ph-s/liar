# examples/crud/: a mock that remembers: every write is answered and then
# seen by the read that follows it. One server serves the whole file, so the
# requests below depend on running in order.

# ── what the store starts as
GET {{host}}/tasks

HTTP 200
[Asserts]
jsonpath "$.total" == 2
jsonpath "$.items[0].title" == "Write the router"


# ── a ?limit= of twenty digits is the 400 a non-integer gets, not a 500
GET {{host}}/tasks
[Query]
limit: 99999999999999999999

HTTP 400
[Asserts]
header "Liar" not exists
jsonpath "$.param" == "limit"
jsonpath "$.detail" contains "is too long"


# ── a POST is transformed (status defaulted), stored, and answered 201
POST {{host}}/tasks
{ "title": "Ship it" }

HTTP 201
[Captures]
new_id: jsonpath "$.id"
[Asserts]
jsonpath "$.id" == 3
jsonpath "$.title" == "Ship it"
jsonpath "$.status" == "open"


# ── and the next read sees it, by id and in the list
GET {{host}}/tasks/{{new_id}}

HTTP 200
[Asserts]
jsonpath "$.title" == "Ship it"


GET {{host}}/tasks

HTTP 200
[Asserts]
jsonpath "$.total" == 3
jsonpath "$.items[2].title" == "Ship it"


# ── the filter reads written data the same way
GET {{host}}/tasks
[Query]
status: open

HTTP 200
[Asserts]
jsonpath "$.total" == 2


# ── a write the route refuses leaves nothing behind
POST {{host}}/tasks
{ "title": "" }

HTTP 422
[Asserts]
jsonpath "$.field" == "title"


GET {{host}}/tasks

HTTP 200
[Asserts]
jsonpath "$.total" == 3


# ── PATCH merges; PUT replaces, and the transform defaults status again
PATCH {{host}}/tasks/{{new_id}}
{ "status": "blocked" }

HTTP 200
[Asserts]
jsonpath "$.status" == "blocked"
jsonpath "$.title" == "Ship it"


PUT {{host}}/tasks/{{new_id}}
{ "title": "Ship it, really" }

HTTP 200
[Asserts]
jsonpath "$.id" == 3
jsonpath "$.title" == "Ship it, really"
jsonpath "$.status" == "open"


# ── an action endpoint: a route that returns the write itself
POST {{host}}/tasks/2/complete

HTTP 200
[Asserts]
jsonpath "$.status" == "done"


GET {{host}}/tasks/2

HTTP 200
[Asserts]
jsonpath "$.status" == "done"


# ── DELETE, then the 404 that proves it
DELETE {{host}}/tasks/{{new_id}}

HTTP 204


GET {{host}}/tasks/{{new_id}}

HTTP 404
[Asserts]
jsonpath "$.id" == "3"


# ── a write to a task that is not there is a 404 and changes nothing
PATCH {{host}}/tasks/99
{ "status": "done" }

HTTP 404


# ── the data a route wrote is gone once the route that resets it runs
POST {{host}}/reset

HTTP 204


GET {{host}}/tasks

HTTP 200
[Asserts]
jsonpath "$.total" == 2
jsonpath "$.items[1].status" == "open"
