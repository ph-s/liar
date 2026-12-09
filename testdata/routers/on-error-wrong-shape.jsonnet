// An onError:: that returns the body itself, not { body, headers }.
{
  onError:: function(e) { code: e.marker, message: e.message },
  '/users': { GET: { body: [] } },
}
