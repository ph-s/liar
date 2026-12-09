# What `liar import` writes for a list a spec sorts: testdata/openapi/stateful-sorts/openapi.yaml,
# imported into an empty folder by run.sh. A sort whose values are the model's fields orders the
# list, the parameter's default when none is asked for, and a tie in ascending id; a value the
# enum does not list is the spec's 400. Every answer is the imported route's own.

# ── No sort asked for is the default, -year; the two books of 1987 are in id order
GET {{host}}/books

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$[*].id" count == 4
jsonpath "$[0].id" == 2
jsonpath "$[1].id" == 4
jsonpath "$[2].id" == 3
jsonpath "$[3].id" == 1


# ── A field ascending, and '-' and one descending
GET {{host}}/books?sort=title

HTTP 200
[Asserts]
jsonpath "$[0].title" == "Beloved"
jsonpath "$[3].title" == "Persuasion"


GET {{host}}/books?sort=-title

HTTP 200
[Asserts]
jsonpath "$[0].title" == "Persuasion"
jsonpath "$[3].title" == "Beloved"


# ── A value the enum does not list breaks the parameter's schema
GET {{host}}/books?sort=pages

HTTP 400


# ── A created book is in the sorted list
POST {{host}}/books
Content-Type: application/json
{"title": "Atonement", "year": 2001}

HTTP 201
[Asserts]
jsonpath "$.id" == 5


GET {{host}}/books

HTTP 200
[Asserts]
jsonpath "$[0].title" == "Atonement"


# ── A list from data/ that keeps nothing sorts too
GET {{host}}/tags?sort_by=label

HTTP 200
[Asserts]
jsonpath "$[0].label" == "blue"
jsonpath "$[1].label" == "red"
