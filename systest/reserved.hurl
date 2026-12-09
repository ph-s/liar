# A router that declares a pattern under /_liar/ does not load: every route
# answers the load error, which names the reserved prefix, and the stored data
# is still answered, empty, since no initial store was read.

GET {{host}}/ok

HTTP 500
[Asserts]
header "Liar" == "config-error"
body contains "route pattern \"/_liar/reset\": the path prefix /_liar/ is reserved for liar's own endpoints"


GET {{host}}/_liar/store

HTTP 200
[Asserts]
header "Liar" == "store"
body == "{}"
