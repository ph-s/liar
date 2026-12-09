# examples/status/: the httpstat.us-style mock. The subject is the envelope
# itself: every route returns a bare {status, headers, body} and liar turns
# it into a real HTTP response: a genuine 404, a genuine redirect, a genuine
# bodiless 204. One block per behaviour the example promises.

# ── GET /status : the catalogue, all 21 codes
GET {{host}}/status

HTTP 200
[Asserts]
header "Content-Type" == "application/json"
header "Liar" not exists
jsonpath "$" count == 21
jsonpath "$[0].code" == 200
jsonpath "$[0].class" == "2xx"


# ── GET /status?class= : filtered by class
GET {{host}}/status
[Query]
class: 4xx

HTTP 200
[Asserts]
jsonpath "$" count == 10
jsonpath "$[*].class" nth 0 == "4xx"
jsonpath "$[*].class" nth 9 == "4xx"


# ── GET /status/{code} : the code as a real response, from the liar file,
#    so no Liar, the marker whose absence means "this is yours"
GET {{host}}/status/404

HTTP 404
[Asserts]
header "Content-Type" == "application/json"
header "Liar" not exists
jsonpath "$.code" == 404
jsonpath "$.text" == "Not Found"
jsonpath "$.class" == "4xx"


# ── GET /status/{code}?format=text : a string body under a non-JSON
#    Content-Type is written through verbatim
GET {{host}}/status/404
[Query]
format: text

HTTP 404
[Asserts]
header "Content-Type" == "text/plain; charset=utf-8"
header "Liar" not exists
body == "404 Not Found"


# ── GET /status/204 : a bodiless status carries no bytes and no Content-Type:
#    liar defaults none onto 204/304
GET {{host}}/status/204

HTTP 204
[Asserts]
header "Content-Type" not exists
bytes count == 0


# ── GET /status/302 : a redirect needs no feature: status plus Location is one,
#    and this asserts the target rather than following it
GET {{host}}/status/302

HTTP 302
[Asserts]
header "Location" == "/status/200"
header "Liar" not exists


# ── GET /status/401 : the header that code implies rides along
GET {{host}}/status/401

HTTP 401
[Asserts]
header "WWW-Authenticate" == "Bearer"


# ── GET /status/503 : Retry-After, from the same headers object
GET {{host}}/status/503

HTTP 503
[Asserts]
header "Retry-After" == "5"


# ── GET /status/200?sleep= : the envelope's `delay`, read from the query
GET {{host}}/status/200
[Query]
sleep: 300

HTTP 200
[Asserts]
duration >= 300


# ── a delay of seconds, not a few hundred milliseconds: the wait is the whole of it, and
#    the response after it is the route's own
GET {{host}}/status/503
[Query]
sleep: 2000

HTTP 503
[Asserts]
duration >= 2000
duration < 4000
header "Retry-After" == "5"
header "Liar" not exists


# ── GET /status/200?sleep=abc : a non-integer sleep is the mock's own 400,
#    not a Jsonnet stack trace -- the same trap {code} avoids above
GET {{host}}/status/200
[Query]
sleep: abc

HTTP 400
[Asserts]
header "Liar" not exists
jsonpath "$.detail" == "?sleep=\"abc\" is not an integer"
jsonpath "$.param" == "sleep"


# ── GET /status/200?sleep=<20 digits> : too long for std.parseInt, so it is
#    counted before it is parsed, and is the mock's own 400, not a stack trace
GET {{host}}/status/200
[Query]
sleep: 99999999999999999999

HTTP 400
[Asserts]
header "Liar" not exists
jsonpath "$.detail" == "?sleep=\"99999999999999999999\" is more than 300000 milliseconds, the longest delay liar waits"
jsonpath "$.param" == "sleep"


# ── GET /status/200?sleep=300001 : one past the longest delay liar waits is the
#    mock's 400, not liar's 500 for an envelope delay out of range
GET {{host}}/status/200
[Query]
sleep: 300001

HTTP 400
[Asserts]
header "Liar" not exists
jsonpath "$.param" == "sleep"


# ── GET /status/999 : an unknown number is the mock's own 404 (dataset is the
#    source of truth), still with no Liar
GET {{host}}/status/999

HTTP 404
[Asserts]
header "Liar" not exists
jsonpath "$.detail" == "not found"
jsonpath "$.id" == "999"


# ── GET /status/abc : a non-numeric code is a 404, not a Jsonnet stack trace:
#    the param is compared as a string, never parsed
GET {{host}}/status/abc

HTTP 404
[Asserts]
header "Liar" not exists
jsonpath "$.detail" == "not found"
jsonpath "$.id" == "abc"


# ── the contrast, spelled out: GET /status/405 is the mock's 405, with the
#    Allow header it declares and no marker …
GET {{host}}/status/405

HTTP 405
[Asserts]
header "Allow" == "GET"
header "Liar" not exists
jsonpath "$.code" == 405


# ── … while POST /status/200 is liar's own 405 for a matched path with the
#    wrong method: same status, but marked, and Allow names GET and HEAD
POST {{host}}/status/200

HTTP 405
[Asserts]
header "Liar" == "method-not-allowed"
header "Allow" == "GET, HEAD"


# ── GET /flaky : every third call is a 503, the same calls on every run.
#    No other block calls it, so these are calls 1 to 4.
GET {{host}}/flaky

HTTP 200
[Asserts]
jsonpath "$.call" == 1
jsonpath "$.ok" == true

GET {{host}}/flaky

HTTP 200
[Asserts]
jsonpath "$.call" == 2

GET {{host}}/flaky
Origin: http://localhost:3000

HTTP 503
[Asserts]
header "Retry-After" == "1"
header "Liar" not exists
# A page on another origin can read the route's own Retry-After, not only liar's marker.
header "Access-Control-Expose-Headers" == "Liar, Retry-After"
jsonpath "$.call" == 3
jsonpath "$.ok" == false

GET {{host}}/flaky

HTTP 200
[Asserts]
jsonpath "$.call" == 4


# ── GET /health : a static route, so the example still shows both halves of the
#    static/dynamic rule
GET {{host}}/health

HTTP 200
[Asserts]
jsonpath "$.ok" == true


# ── a path matching no route at all is liar's own 404 and says so
GET {{host}}/nope

HTTP 404
[Asserts]
header "Liar" == "not-found"
