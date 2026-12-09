// The baskets operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Basket = import '../model/Basket.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local time = import 'liar/time.libsonnet';
local url = import 'liar/url.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  ChangeBasket: import '../schema/ChangeBasket.json',
  NewBasket: schemaFiles.of('NewBasket'),
};

{
  '/baskets': {
    // listBaskets
    GET(req):
      local responses = {
        '200': { status: 200, body: [Basket.new(r) for r in store.rows('Basket')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addBasket
    POST(req):
      // compute and refuse run only on a body NewBasket accepts; one that breaks it is answered '400' first.
      // TODO(liar): set items[].color, items[].currency, items[].price, status and total here.
      local compute(rec) = rec;
      // To turn the request down, return a declared status here.
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.foldl(std.objectRemoveKey, ['createdAt', 'id', 'total'], req.body) else {};
      local now = time.now();
      local drawn = { channel: 'web' } + fields + { id: store.nextId('Basket'), createdAt: now };
      local base = drawn.id;
      // What the body leaves out below the top, filled in so the record stored is valid.
      local proposed = drawn
                       + (if 'items' in drawn then {
                            items: if !std.isArray(drawn.items) then drawn.items else [
                              local item = drawn.items[i];
                              if !std.isObject(item) then item else
                                item
                                + (if 'color' in item then {} else { color: 'red' })
                                + (if 'currency' in item then {} else { currency: 'EUR' })
                                + (if 'price' in item then {} else { price: local seed = rand.derive(rand.derive(base, 3), i + 1); rand.between(seed, 1, 50000) })
                              for i in std.range(0, std.length(drawn.items) - 1)
                            ],
                          } else {})
                       + (if 'shipping' in drawn then {
                            shipping: if !std.isObject(drawn.shipping) then drawn.shipping else
                              drawn.shipping
                              + (if 'method' in drawn.shipping then {} else { method: 'post' })
                              + (if 'zone' in drawn.shipping then {} else { zone: 'eu' }),
                          } else {});
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Basket.new(rec) },
        '400': http.empty(400),
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Basket: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.NewBasket, invalid: '400', required: true },
      }, response),
  },
  '/baskets/{basketId}': {
    // getBasket
    GET(req):
      local stored = store.get('Basket', req.path.basketId);
      local found = if stored == null then null else Basket.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'basketId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // replaceBasket
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    PUT(req):
      local responses = {
        '200': { status: 200, body: Basket.new() },
        '404': http.empty(404),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'basketId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.NewBasket, invalid: '404', required: true },
      }, response),
    // changeBasket
    PATCH(req):
      // compute and refuse run only on a body ChangeBasket accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Basket', req.path.basketId);
      local fields = if std.isObject(req.body) then std.foldl(std.objectRemoveKey, ['createdAt', 'id', 'total'], req.body) else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['createdAt', 'id', 'total'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Basket.new(rec) },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Basket: { [req.path.basketId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'basketId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.ChangeBasket, invalid: '404', required: true },
      }, response),
    // dropBasket
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Basket', req.path.basketId);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['204'] { store: { Basket: { [req.path.basketId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'basketId', 'in': 'path', type: 'integer', schema: { minimum: 1, type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
