// http.reject outside a route: liar eval answers no request, so there is
// nothing to reject, and the call is an error like any other.
local http = import 'liar/http.libsonnet';

http.reject('no request')
