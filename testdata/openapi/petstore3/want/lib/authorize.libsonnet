// Who may call each operation, from the spec's securitySchemes and security. liar import
// wrote it; it is yours to edit.
//
// Each scheme says whether a request carries its credential, and is true until you write what it
// checks, so every request is let through as before. liar.jsonnet wraps the routes with wrap:
// an operation below whose requirements none is met, every scheme of one carrying its credential,
// is answered its status before its route runs.
local http = import 'liar/http.libsonnet';

local schemes = {
  // TODO(liar): return whether req carries the api_key header.
  api_key(req): true,
  // TODO(liar): return whether req carries an Authorization: Bearer token.
  petstore_auth(req): true,
};

local requires = {
  'DELETE /pet/{petId}': { status: 401, any: [['petstore_auth']] },
  'GET /pet/findByStatus': { status: 401, any: [['petstore_auth']] },
  'GET /pet/findByTags': { status: 401, any: [['petstore_auth']] },
  'GET /pet/{petId}': { status: 401, any: [['api_key'], ['petstore_auth']] },
  'GET /store/inventory': { status: 401, any: [['api_key']] },
  'POST /pet': { status: 401, any: [['petstore_auth']] },
  'POST /pet/{petId}': { status: 401, any: [['petstore_auth']] },
  'POST /pet/{petId}/uploadImage': { status: 401, any: [['petstore_auth']] },
  'PUT /pet': { status: 401, any: [['petstore_auth']] },
};

local met(req, any) = std.length([r for r in any if std.length([s for s in r if !schemes[s](req)]) == 0]) > 0;
local call(h, req) = if std.isFunction(h) then h(req) else h;

{
  // routes, each handler answering its operation's status first where no requirement is met.
  wrap(routes):: {
    [p]: {
      [m]:
        local h = routes[p][m];
        local k = m + ' ' + p;
        if !std.objectHas(requires, k) then h
        else function(req) if met(req, requires[k].any) then call(h, req) else http.empty(requires[k].status)
      for m in std.objectFields(routes[p])
    }
    for p in std.objectFields(routes)
  },
}
