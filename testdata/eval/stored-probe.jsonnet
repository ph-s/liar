// Calls the routes of stored-router.jsonnet as the server would.
local router = import 'stored-router.jsonnet';
local req(path={}, query={}) = { method: 'GET', path: path, query: query };
{
  list: router['/pets'].GET(req(query={ kind: 'cat' })).body,
  one: router['/pets/{id}'].GET(req(path={ id: '2' })).body,
  missing: router['/pets/{id}'].GET(req(path={ id: '9' })).status,
  next: router['/pets/next'].GET(req()).body.next,
}
