// The charges operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Charge = import '../model/Charge.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  ChargeCreate: import '../schema/ChargeCreate.json',
  ChargeUpdate: import '../schema/ChargeUpdate.json',
};

{
  '/charges': {
    // listCharges
    GET(req):
      local page = api.page([Charge.new(r) for r in store.rows('Charge')], req, { after: 'starting_after', before: 'ending_before', default: 10, key: 'id', size: 'limit', style: 'cursor' });
      local responses = {
        '200': { status: 200, body: {
          data: [Charge.new({}, rand.derive(0, 1))],
          has_more: rand.pick(rand.derive(0, 2), [true, false]),
          object: 'list',
          url: 'url-' + rand.between(rand.derive(0, 4), 1, 1000),
        } + { data: page.items } + { has_more: page.hasMore } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'limit', 'in': 'query', type: 'integer', schema: { default: 10, maximum: 100, minimum: 1, type: 'integer' }, invalid: '400' },
        ],
      }, response),
    // createCharge
    POST(req):
      // compute and refuse run only on a body ChargeCreate accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: std.toString(store.nextId('Charge')) };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Charge.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['200'] { store: { Charge: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.ChargeCreate, invalid: '400', required: true },
      }, response),
  },
  '/charges/{charge}': {
    // getCharge
    GET(req):
      local stored = store.get('Charge', req.path.charge);
      local found = if stored == null then null else Charge.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // updateCharge
    POST(req):
      // compute and refuse run only on a body ChargeUpdate accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Charge', req.path.charge);
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Charge.new(rec) },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['200'] { store: { Charge: { [req.path.charge]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.ChargeUpdate, invalid: '400' },
      }, response),
  },
}
