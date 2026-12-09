# examples/static/: the smallest mock: every route serves an imported JSON
# file as-is, no route is a function, no request is ever looked at.

# ── an imported array is served as an array, not a quoted string
GET {{host}}/users

HTTP 200
[Asserts]
header "Content-Type" == "application/json"
jsonpath "$" count == 2
jsonpath "$[0].id" == 1
jsonpath "$[0].name" == "Alice Archer"
jsonpath "$[1].name" == "Bob Baker"


# ── an imported object keeps its nesting
GET {{host}}/settings

HTTP 200
[Asserts]
jsonpath "$.featureFlags.darkMode" == true
jsonpath "$.featureFlags.beta" == false
jsonpath "$.supportEmail" == "support@example.com"


# ── nothing else is declared
GET {{host}}/health

HTTP 404
[Asserts]
header "Liar" == "not-found"
