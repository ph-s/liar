// The same 10,000 users as liar.jsonnet, once served from the written data and
// once as a static document through the same library calls, so the difference
// between /users and /static/users is what a collection that can change costs
// and nothing else.
local api = import 'liar/api.libsonnet';
local users = api.stored('users');
local staticUsers = { rows: import 'users.json', key: 'id' };

{
  store:: { users: api.index(import 'users.json', 'id') },

  '/users': api.list(users, 'department') + api.create(users),
  '/users/{id}': api.one(users) + api.patch(users),

  '/static/users': api.list(staticUsers, 'department'),
  '/static/users/{id}': api.one(staticUsers),
}
