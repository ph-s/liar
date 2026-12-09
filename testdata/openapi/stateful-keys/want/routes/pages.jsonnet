// The pages operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Page = import '../model/Page.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Page: import '../schema/Page.json',
};

{
  '/pages': {
    // listPages
    GET(req):
      local responses = {
        '200': { status: 200, body: [Page.new(r) for r in store.rows('Page')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addPage
    POST(req):
      // compute and refuse run only on a body Page accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields + (if 'slug' in fields then {} else { slug: std.toString(store.nextId('Page')) });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.slug)) }, body: Page.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Page: { [std.toString(rec.slug)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Page, invalid: '400' },
      }, response),
  },
  '/pages/{slug}': {
    // getPage
    GET(req):
      local stored = store.get('Page', req.path.slug);
      local found = if stored == null then null else Page.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // deletePage
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Page', req.path.slug);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['204'] { store: { Page: { [req.path.slug]: null } } };
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
