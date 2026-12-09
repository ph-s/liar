# What `liar import` writes for a spec whose resources it makes stateful, served as it lands:
# testdata/openapi/stateful-paths/openapi.yaml, imported into an empty folder by run.sh. A
# nested resource keeps what a client writes under its parent, a create says where the record
# is, and a singleton keeps its one record. Every answer is the imported route's own.

# ── The seed pet, under the owner the spec's examples give it
GET {{host}}/v2/owners/1/pets/1

HTTP 200
[Asserts]
header "Liar" not exists
jsonpath "$.id" == 1
jsonpath "$.ownerId" == 1
jsonpath "$.name" == "Rex"


# ── A create under owner 1 takes its ownerId from the path and answers where it is
POST {{host}}/v2/owners/1/pets
Content-Type: application/json
{"name": "Kit"}

HTTP 201
[Asserts]
header "Location" == "/v2/owners/1/pets/2"
jsonpath "$.id" == 2
jsonpath "$.ownerId" == 1
jsonpath "$.name" == "Kit"


# ── It is listed under owner 1, and read back
GET {{host}}/v2/owners/1/pets

HTTP 200
[Asserts]
jsonpath "$" count == 2
jsonpath "$[1].name" == "Kit"


# ── Under another owner it is not there
GET {{host}}/v2/owners/2/pets/2

HTTP 404


# ── A replace keeps its key and parent, whatever the body says
PUT {{host}}/v2/owners/1/pets/2
Content-Type: application/json
{"name": "Kat"}

HTTP 200
[Asserts]
jsonpath "$.id" == 2
jsonpath "$.ownerId" == 1
jsonpath "$.name" == "Kat"


# ── A delete removes it, and a read is then the spec's 404
DELETE {{host}}/v2/owners/1/pets/2

HTTP 204

GET {{host}}/v2/owners/1/pets/2

HTTP 404


# ── The singleton keeps a merge patch
PATCH {{host}}/v2/settings
Content-Type: application/merge-patch+json
{"theme": "light"}

HTTP 200
[Asserts]
jsonpath "$.theme" == "light"
jsonpath "$.language" == "en"

GET {{host}}/v2/settings

HTTP 200
[Asserts]
jsonpath "$.theme" == "light"
