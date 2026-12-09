# req.authority is the Host header as the client sent it, so a route builds an absolute link
# back to a mock on a port of its own; req.host drops the port.

# ── the link names the port the mock runs on, the one {{host}} has
GET {{host}}/users/7

HTTP 200
[Asserts]
header "Location" == "{{host}}/users/7"
jsonpath "$.host" == "127.0.0.1"


# ── the name is lowercased and the port kept as sent
GET {{host}}/users/7
Host: LocalHost:8080

HTTP 200
[Asserts]
header "Location" == "http://localhost:8080/users/7"
jsonpath "$.authority" == "localhost:8080"
jsonpath "$.host" == "localhost"


# ── an IPv6 address keeps its brackets, which a URL needs
GET {{host}}/users/7
Host: [::1]:9090

HTTP 200
[Asserts]
header "Location" == "http://[::1]:9090/users/7"
jsonpath "$.host" == "::1"
