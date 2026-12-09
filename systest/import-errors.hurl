# What `liar import` writes for a spec whose 4xx responses share one error schema, served as it
# lands: testdata/openapi/errors-shared/openapi.yaml, imported into an empty folder by run.sh.
# liar's own answers to a request the spec does not describe (a body that is not JSON, a path
# or a method it does not declare) take the spec's Error shape, { code, message }, through the
# router's onError::. They are still liar's: the status is liar's, and Liar marks them.

# ── A body that is not JSON: liar's 400, in the spec's shape
POST {{host}}/widgets
Content-Type: application/json
```
{not json
```

HTTP 400
[Asserts]
header "Liar" == "bad-request"
header "Content-Type" == "application/json"
jsonpath "$.code" isString
jsonpath "$.message" startsWith "request body is not valid JSON"
jsonpath "$.error" not exists


# ── A path the spec does not have: liar's 404, in the spec's shape
GET {{host}}/gadgets

HTTP 404
[Asserts]
header "Liar" == "not-found"
jsonpath "$.code" isString
jsonpath "$.message" == "no route matches GET /gadgets"
jsonpath "$.nearest" not exists


# ── A method the path does not declare: liar's 405, in the spec's shape, with liar's Allow
DELETE {{host}}/widgets

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
header "Allow" == "GET, HEAD, POST"
jsonpath "$.code" isString
jsonpath "$.message" == "route /widgets does not allow DELETE (allowed: GET, HEAD, POST)"


# ── A widget there is none of: the imported route's own 404, unmarked, in the same shape
GET {{host}}/widgets/999

HTTP 404
[Asserts]
header "Liar" not exists
jsonpath "$.code" isString
jsonpath "$.message" isString
