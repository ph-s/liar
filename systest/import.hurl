# What `liar import` writes for a real public spec, served as it lands: the Swagger
# Petstore (testdata/openapi/petstore3/openapi.yaml), imported into an empty folder by
# run.sh. Every answer is the imported route's own, so none carries a Liar marker.

# ── Every path is served under the spec's server path, /api/v3; from / there is none
GET {{host}}/pet/10

HTTP 404
[Asserts]
header "Liar" == "not-found"


# ── A lookup answers its record from data/Pet.json, which import starts with one pet of
#    the spec's field examples; the model adds seeded values for the rest, the same on
#    every run
GET {{host}}/api/v3/pet/10

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.id" == 10
jsonpath "$.name" == "doggie"
jsonpath "$.category.name" == "Dogs"
jsonpath "$.photoUrls[0]" == "photoUrls-672"
jsonpath "$.status" == "sold"


# ── An id with no record gets the spec's 404
GET {{host}}/api/v3/pet/7

HTTP 404
[Asserts]
header "Liar" not exists
body == ""


# ── A path parameter of the wrong type gets the spec's 404, though it declares a 400 too
GET {{host}}/api/v3/pet/seven

HTTP 404
[Asserts]
header "Liar" not exists
body == ""


# ── A list answers the records, filtered by a query parameter named like a field
GET {{host}}/api/v3/pet/findByStatus?status=sold

HTTP 200
[Asserts]
jsonpath "$" count == 1
jsonpath "$[0].name" == "doggie"


GET {{host}}/api/v3/pet/findByStatus?status=available

HTTP 200
[Asserts]
jsonpath "$" count == 0


# ── A required query parameter left out is refused with the spec's 400
GET {{host}}/api/v3/pet/findByStatus

HTTP 400
[Asserts]
header "Liar" not exists
body == ""


# ── An array parameter matches a record holding any of its values; a tag matches by name
GET {{host}}/api/v3/pet/findByTags?tags=none&tags=name-890

HTTP 200
[Asserts]
jsonpath "$" count == 1


# ── Pet is stateful: a create stores the body under the next id, and answers the spec's
#    own 200 with the record over the model's defaults
POST {{host}}/api/v3/pet
Content-Type: application/json
{ "name": "rex", "photoUrls": [] }

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.id" == 11
jsonpath "$.name" == "rex"
jsonpath "$.photoUrls" count == 0


# ── ...which a lookup then reads
GET {{host}}/api/v3/pet/11

HTTP 200
[Asserts]
jsonpath "$.name" == "rex"


# ── A replace names its record by the id in the body
PUT {{host}}/api/v3/pet
Content-Type: application/json
{ "id": 11, "name": "max", "photoUrls": [], "status": "available" }

HTTP 200
[Asserts]
jsonpath "$.name" == "max"


GET {{host}}/api/v3/pet/findByStatus?status=available

HTTP 200
[Asserts]
jsonpath "$" count == 1
jsonpath "$[0].name" == "max"


# ── A delete removes it, and then it is the spec's 404, to read or to delete again
DELETE {{host}}/api/v3/pet/11

HTTP 200


GET {{host}}/api/v3/pet/11

HTTP 404
[Asserts]
header "Liar" not exists


DELETE {{host}}/api/v3/pet/11

HTTP 404


# ── A replace of an id with no record is the spec's 404
PUT {{host}}/api/v3/pet
Content-Type: application/json
{ "id": 11, "name": "max", "photoUrls": [] }

HTTP 404
[Asserts]
header "Liar" not exists


# ── A body that breaks the Pet schema gets the spec's own 400, which declares no
#    content; the violations go to std.trace, for liar serve -v
POST {{host}}/api/v3/pet
Content-Type: application/json
{ "name": 1 }

HTTP 400
[Asserts]
header "Liar" not exists
body == ""


# ── Prefer: code= picks another declared status
GET {{host}}/api/v3/pet/10
Prefer: code=404

HTTP 404
[Asserts]
header "Liar" not exists
body == ""


# ── The spec's default response answers any other status
GET {{host}}/api/v3/pet/10
Prefer: code=503

HTTP 503
[Asserts]
header "Liar" not exists


# ── A string response, with the headers the spec declares for it
GET {{host}}/api/v3/user/login

HTTP 200
[Asserts]
jsonpath "$" == "string-917"
header "X-Rate-Limit" == "762"
header "X-Expires-After" == "2025-01-06T12:00:00Z"


# ── An operation of the store tag, from its own route file
GET {{host}}/api/v3/store/order/10

HTTP 200
[Asserts]
jsonpath "$.status" == "approved"
jsonpath "$.quantity" == 7
