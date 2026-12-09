// The api combinators over written data: a stored document read by list/one and
// written by create/replace/patch/remove, plus a reset and a dump route a user
// writes themselves.
local api = import 'liar/api.libsonnet';
local store = import 'liar/store.libsonnet';
local users = api.stored('users');
local tagged = api.stored('tagged', transform=function(req, body) body { source: 'mock' });

{
  store:: {
    users: api.index([
      { id: 1, name: 'al', tier: 'gold' },
      { id: 2, name: 'bob', tier: 'free' },
      { id: 10, name: 'cy', tier: 'free' },
    ], 'id'),
    tagged: {},
  },

  '/users': api.list(users, 'tier') + api.create(users),
  '/users/{id}': api.one(users) + api.replace(users) + api.patch(users) + api.remove(users),
  '/tagged': api.create(tagged) + api.list(tagged),
  '/tagged/{id}': api.patch(tagged),
  // A route whose parameter is not called id names it.
  '/pets/{petId}': api.one(users, param='petId') + api.replace(users, param='petId')
                   + api.patch(users, param='petId') + api.remove(users, param='petId'),
  // ... and one that does not is told which it has.
  '/misnamed/{petId}': api.one(users),

  '/_reset': { POST(req): { status: 204, body: null, store: store.resetTo(req.store, $.store) } },
  '/_dump': { GET(req): { body: req.store } },
  '/_rows': { GET(req): { body: store.rows('users') } },
  // The object form is refused, naming the call that works.
  '/_rows-object': { GET(req): { body: store.rows(req.store.users) } },
  '/_get/{id}': { GET(req): { body: { rec: store.get('users', req.path.id) } } },
  '/echo': { POST(req): { body: req } },
}
