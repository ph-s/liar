// The members operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Member = import '../model/Member.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Member: import '../schema/Member.json',
};

{
  '/members': {
    // listMembers
    GET(req):
      local responses = {
        '200': { status: 200, body: [Member.new(r) for r in store.rows('Member')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addMember
    POST(req):
      // compute and refuse run only on a body Member accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields + (if 'username' in fields then {} else { username: std.toString(store.nextId('Member')) });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.username)) }, body: Member.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Member: { [std.toString(rec.username)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Member, invalid: '400' },
      }, response),
  },
  '/members/{username}': {
    // getMember
    GET(req):
      local stored = store.get('Member', req.path.username);
      local found = if stored == null then null else Member.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // replaceMember
    PUT(req):
      // compute and refuse run only on a body Member accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Member', req.path.username);
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = if found == null then fields else fields + { [k]: found[k] for k in ['username'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Member.new(rec) },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['200'] { store: { Member: { [req.path.username]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Member, invalid: '400' },
      }, response),
    // deleteMember
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Member', req.path.username);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['204'] { store: { Member: { [req.path.username]: null } } };
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
