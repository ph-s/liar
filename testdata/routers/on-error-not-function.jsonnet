// An onError:: that is a body, not a function of the error.
{
  onError:: { body: { code: 'error' } },
  '/users': { GET: { body: [] } },
}
