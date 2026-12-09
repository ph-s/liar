// An onError:: that raises for every error: each sample a load tries is a
// warning, and the routes still load and serve.
{
  onError:: function(e) error 'no shape for ' + e.marker,
  '/users': { GET: { body: [] } },
}
