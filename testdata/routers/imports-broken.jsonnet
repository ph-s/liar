// A router that loads, and imports two files that only route functions read. Jsonnet reads
// such a file when a request reaches the route, so a load that succeeds says nothing about it.
// One file names a variable that is not defined, and one is right. A file that does not parse
// is written by the test that needs it, since every Jsonnet file here is formatted.
local good = import 'imports-broken/good.libsonnet';
local unbound = import 'imports-broken/unbound.libsonnet';

{
  '/good': { GET(req): { body: good.hi('b') } },
  '/unbound': { GET(req): { body: unbound.hi('c') } },
}
