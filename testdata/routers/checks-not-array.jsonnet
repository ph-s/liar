// The checks are one string rather than a list of them.
{
  checks:: 'users[1].id: a duplicate',
  '/users': { GET: { body: [] } },
}
