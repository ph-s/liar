// The tags operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Tag = import '../model/Tag.libsonnet';
local http = import 'liar/http.libsonnet';
local jsonpatch = import 'liar/jsonpatch.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Tag: schemaFiles.ignoring(import '../schema/Tag.json', 'readOnly'),
};

{
  '/tags': {
    // listTags
    GET(req):
      local responses = {
        '200': { status: 200, body: [Tag.new(r) for r in store.rows('Tag')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addTag
    POST(req):
      // compute and refuse run only on a body Tag accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Tag') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Tag.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Tag: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Tag, invalid: '400' },
      }, response),
  },
  '/tags/{tagId}': {
    // getTag
    GET(req):
      local stored = store.get('Tag', req.path.tagId);
      local found = if stored == null then null else Tag.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'tagId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // patchTag
    PATCH(req):
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Tag', req.path.tagId);
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local patched = if found == null then null else if std.length(std.findSubstr('json-patch', std.asciiLower(std.get(req.headers, 'Content-Type', '')))) > 0 then jsonpatch.attempt(found, req.body) else { doc: std.mergePatch(found, fields), 'error': null };
      local proposed = if patched == null || patched['error'] != null then found else if std.isObject(patched.doc) then patched.doc + { [k]: found[k] for k in ['id'] if k in found } else patched.doc;
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Tag.new(rec) },
        '400': http.empty(400),
        '404': http.empty(404),
      };
      local response = if patched != null && patched['error'] != null then std.trace('the JSON Patch does not apply: ' + patched['error'], responses['400']) else if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Tag: { [req.path.tagId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'tagId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.Tag, invalid: '400', jsonPatch: true },
      }, response),
  },
}
