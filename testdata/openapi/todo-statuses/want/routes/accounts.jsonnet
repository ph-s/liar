// The accounts operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Account = import '../model/Account.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Account: import '../schema/Account.json',
};

{
  '/accounts': {
    // listAccounts
    GET(req):
      local responses = {
        '200': { status: 200, body: [Account.new(r) for r in store.rows('Account')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // openAccount
    POST(req):
      // compute and refuse run only on a body Account accepts; one that breaks it is answered '400' first.
      // Set computed fields here.
      local compute(rec) = rec;
      // TODO(liar): when the owner is under 18, or the currency is not one the bank holds, return '422'.
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local found = if 'id' in fields then store.get('Account', std.toString(fields.id)) else null;
      local proposed = fields + (if 'id' in fields then {} else { id: std.toString(store.nextId('Account')) });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Account.new(rec) },
        '400': http.empty(400),
        '401': http.empty(401),
        '409': http.empty(409),
        '422': http.empty(422),
      };
      local response = if found != null then responses['409'] else if refused != null then responses[refused] else responses['201'] { store: { Account: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Account, invalid: '400' },
      }, response),
  },
  '/accounts/{id}': {
    // get_accounts_id
    GET(req):
      local stored = store.get('Account', req.path.id);
      local found = if stored == null then null else Account.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // changeAccount
    PATCH(req):
      // compute and refuse run only on a body Account accepts; one that breaks it is answered '404' first.
      // Set computed fields here.
      local compute(rec) = rec;
      // TODO(liar): when the request should get '412' (Precondition Failed), return it.
      local refuse(rec) = null;
      local found = store.get('Account', req.path.id);
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Account.new(rec) },
        '404': http.empty(404),
        '412': http.empty(412),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Account: { [req.path.id]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Account, invalid: '404' },
      }, response),
    // closeAccount
    DELETE(req):
      // TODO(liar): when the request should get '409', return it.
      local refuse(rec) = null;
      local found = store.get('Account', req.path.id);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
        '404': http.empty(404),
        '409': http.empty(409),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['204'] { store: { Account: { [req.path.id]: null } } };
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
