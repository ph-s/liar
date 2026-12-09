// The accounts operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local schemaFiles = import '../lib/schemas.libsonnet';
local Account = import '../model/Account.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Account: schemaFiles.ignoring(import '../schema/Account.json', 'readOnly'),
};

{
  '/accounts': {
    // listAccounts
    // TODO(liar): use the X-Tenant header in this answer.
    GET(req):
      local responses = {
        '200': { status: 200, headers: { 'X-Page': '1', 'X-Total-Count': std.toString(rand.between(rand.derive(0, 2), 0, 999)) }, body: api.filter([Account.new(r) for r in store.rows('Account')], req, { name: 'roles', delimiter: ',' }) },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'roles', 'in': 'query', items: 'string', delimiter: ',', schema: { items: { type: 'string' }, type: 'array' }, invalid: '400' },
          { name: 'X-Tenant', 'in': 'header', required: true, schema: { pattern: '^t-[0-9]{3}$', type: 'string' }, invalid: '400' },
        ],
      }, response),
    // addAccount
    POST(req):
      // compute and refuse run only on a body Account accepts; one that breaks it is answered '422' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Account') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Account.new(rec) },
        '422': errors.at(422) + { headers: { 'Content-Type': 'application/problem+json' } },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Account: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Account, invalid: '422', required: true },
      }, response),
  },
  '/accounts/{accountId}': {
    // getAccount
    GET(req):
      local stored = store.get('Account', req.path.accountId);
      local found = if stored == null then null else Account.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': errors.at(404) + { headers: { 'Content-Type': 'application/problem+json' } },
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'accountId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // replaceAccount
    PUT(req):
      // compute and refuse run only on a body Account accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Account', req.path.accountId);
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = if found == null then fields else fields + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Account.new(rec) },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Account: { [req.path.accountId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'accountId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.Account, invalid: '404' },
      }, response),
    // updateAccount
    PATCH(req):
      // compute and refuse run only on a body Account accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Account', req.path.accountId);
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Account.new(rec) },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['200'] { store: { Account: { [req.path.accountId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'accountId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.Account, invalid: '400' },
      }, response),
    // removeAccount
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Account', req.path.accountId);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['204'] { store: { Account: { [req.path.accountId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'accountId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
