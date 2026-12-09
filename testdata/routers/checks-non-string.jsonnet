// The checks list a problem as an object rather than a sentence.
{
  checks:: ['users[0].id: missing', { path: 'users[1].id' }],
  '/users': { GET: { body: [] } },
}
