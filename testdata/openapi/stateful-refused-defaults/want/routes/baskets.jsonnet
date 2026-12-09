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
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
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
      // TODO(liar): set items[].currency here.
      local compute(rec) = rec;
      // To turn the request down, return a declared status here.
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local drawn = fields { id: store.nextId('Basket') };
      local base = drawn.id;
      // What the body leaves out below the top, filled in so the record stored is valid.
      local proposed = drawn
                       + (if 'items' in drawn then {
                            items: if !std.isArray(drawn.items) then drawn.items else [
                              local item = drawn.items[i];
                              if !std.isObject(item) then item else
                                item
                                + (if 'currency' in item then {} else { currency: 'USD' })
                              for i in std.range(0, std.length(drawn.items) - 1)
                            ],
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
  },
}
