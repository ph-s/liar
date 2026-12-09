// The authors operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local AuthorResource = import '../model/AuthorResource.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  createAuthorBody: schemaFiles.ignoring(schemaFiles.of('createAuthorBody'), 'readOnly'),
};

{
  '/authors': {
    // listAuthors
    GET(req):
      local responses = {
        '200': { status: 200, headers: { 'Content-Type': 'application/vnd.api+json' }, body: {
          data: [AuthorResource.new({}, rand.derive(0, 1))],
        } + { data: [AuthorResource.new(r) for r in store.rows('AuthorResource')] } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // createAuthor
    POST(req):
      // compute and refuse run only on a body its schema accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = local body = if std.isObject(req.body) then std.get(req.body, 'data') else null; if std.isObject(body) then std.objectRemoveKey(body, 'id') else {};
      local proposed = fields { id: std.toString(store.nextId('AuthorResource')) };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { 'Content-Type': 'application/vnd.api+json', Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: {
          data: AuthorResource.new({}, rand.derive(0, 1)),
        } + { data: AuthorResource.new(rec) } },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { AuthorResource: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.createAuthorBody, invalid: '400' },
      }, response),
  },
  '/authors/{id}': {
    // getAuthor
    GET(req):
      local stored = store.get('AuthorResource', req.path.id);
      local found = if stored == null then null else AuthorResource.new(stored);
      local responses = {
        '200': { status: 200, headers: { 'Content-Type': 'application/vnd.api+json' }, body: {
          data: AuthorResource.new({}, rand.derive(0, 1)),
          links: {
            'self': 'self-' + rand.between(rand.derive(rand.derive(0, 2), 1), 1, 1000),
          },
        } + { data: found } },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // deleteAuthor
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('AuthorResource', req.path.id);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['204'] { store: { AuthorResource: { [req.path.id]: null } } };
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
