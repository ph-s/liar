// onError written with one colon is a route named "onError", which is not a
// path.
{
  onError: function(e) { body: { code: e.marker } },
  '/users': { GET: { body: [] } },
}
