// A router that calls http.reject while it loads. No request is being answered,
// so there is nothing to reject: the router does not load, a config error.
local http = import 'liar/http.libsonnet';

http.reject('no request yet')
