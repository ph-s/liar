// The checks import a file that is not there. The routes still load and serve.
{
  checks:: (import 'no-such-check.libsonnet'),
  '/users': { GET: { body: [] } },
}
