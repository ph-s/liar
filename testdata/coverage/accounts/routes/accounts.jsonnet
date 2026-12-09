// The accounts operations.
//
// Each declares what the spec does: the status it answers with (default), every status
// it can answer (responses), and the schema of its request body. respond.answer, in
// ../lib/respond.libsonnet, picks the response.

local respond = import '../lib/respond.libsonnet';
local Account = import '../model/Account.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Account: import '../schema/Account.json',
};

{
  '/accounts': {
    // listAccounts
    GET(req): respond.answer(req, {
      default: '200',
      responses: {
        '200': { status: 200, body: [Account.new(r) for r in store.rows('Account')] },
      },
    }),
    // openAccount
    POST(req):
      // compute and refuse run only on a body Account accepts; one that breaks it is answered '400' first.
      // Set computed fields here.
      local compute(rec) = rec;
      // No credentials is the first refusal; the bank holds euros and dollars only. The spec's
      // age rule needs a date of birth Account does not have, so it is not checked.
      local refuse(rec) =
        if std.get(req.headers, 'Authorization', '') == '' then '401'
        else if !std.member(['EUR', 'USD'], std.get(rec, 'currency', '')) then '422'
        else null;
      local fields = respond.fields(req);
      local found = if 'id' in fields then store.get('Account', std.toString(fields.id)) else null;
      local proposed = fields + (if 'id' in fields then {} else { id: std.toString(store.nextId('Account')) });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      respond.answer(req, {
        default: if found != null then '409' else if refused != null then refused else '201',
        store: { Account: { [std.toString(rec.id)]: rec } },
        body: { schema: schemas.Account, invalid: '400' },
        responses: {
          '201': { status: 201, headers: { Location: respond.location(req, rec.id) }, body: Account.new(rec) },
          '400': respond.empty(400),
          '401': respond.empty(401),
          '409': respond.empty(409),
          '422': respond.empty(422),
        },
      }),
  },
  '/accounts/{id}': {
    // get_accounts_id
    GET(req):
      local stored = store.get('Account', req.path.id);
      local found = if stored == null then null else Account.new(stored);
      respond.answer(req, {
        default: if found == null then '404' else '200',
        responses: {
          '200': { status: 200, body: found },
          '404': respond.empty(404),
        },
      }),
    // changeAccount
    PATCH(req):
      // compute and refuse run only on a body Account accepts; one that breaks it is answered '404' first.
      // Set computed fields here.
      local compute(rec) = rec;
      // An If-Match naming another account than this one is a precondition that fails.
      local refuse(rec) =
        local match = std.get(req.headers, 'If-Match', '');
        if match != '' && match != '"' + req.path.id + '"' then '412' else null;
      local found = store.get('Account', req.path.id);
      local fields = respond.fields(req);
      local proposed = respond.kept(std.mergePatch(found, fields), found, ['id']);
      local refused = refuse(proposed);
      local rec = compute(proposed);
      respond.answer(req, {
        default: if found == null then '404' else if refused != null then refused else '200',
        store: { Account: { [req.path.id]: rec } },
        body: { schema: schemas.Account, invalid: '404' },
        responses: {
          '200': { status: 200, body: Account.new(rec) },
          '404': respond.empty(404),
          '412': respond.empty(412),
        },
      }),
    // closeAccount
    DELETE(req):
      // The bank's own account cannot be closed.
      local refuse(rec) = if rec != null && std.get(rec, 'owner', '') == 'bank' then '409' else null;
      local found = store.get('Account', req.path.id);
      local refused = refuse(found);
      respond.answer(req, {
        default: if found == null then '404' else if refused != null then refused else '204',
        store: { Account: { [req.path.id]: null } },
        responses: {
          '204': { status: 204, body: null },
          '404': respond.empty(404),
          '409': respond.empty(409),
        },
      }),
  },
}
