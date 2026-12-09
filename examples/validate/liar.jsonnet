// Validating what the frontend sends, in the mock that answers it.
//
// A mock usually only has to *return* something. This one also judges what it
// is given, in two layers that stay visible in the response:
//
//   schema  schema/order.json, checked by liar's own validator through
//           liar/schema.libsonnet: types, required fields, unexpected
//           fields, minimums. One value at a time, and the same answer any
//           JSON Schema validator would give, because it *is* one. A frontend
//           can hold the very same file and catch these before sending.
//   rules   everything a schema cannot express, because each one needs a
//           second thing to compare against: the catalogue, the stock level,
//           the arithmetic the client claims to have done. Plain Jsonnet over
//           the same body.
//
// The point of the pair: `{"sku": "SKU-9999", "qty": 99, "total": 1}` is a
// perfectly valid instance of schema/order.json. Every attribute has the right
// type, nothing is missing, and it is still an order this shop cannot accept.
//
//   liar serve
//   curl -sX POST localhost:8080/orders -H 'Content-Type: application/json' \
//     -d '{"userId": 1, "lines": [{"sku": "SKU-1003", "qty": 2}], "total": 6900}'
//
// The route keeps nothing: it returns no `store`, so a 201 means "this would
// have been accepted". What the request *says* is the subject.
local catalogue = import 'data/products.json';
local api = import 'liar/api.libsonnet';
local errors = import 'liar/errors.libsonnet';
local schema = import 'liar/schema.libsonnet';
local order = import 'schema/order.json';

// Built once, beside the routes, so a lookup is not a scan of the catalogue.
local bySku = api.index(catalogue, 'sku');

{
  // What we sell. The frontend reads this to build an order; the rules below
  // judge one against the same list, so the two can never disagree.
  '/products': {
    GET: { body: catalogue },
  },

  '/orders': {
    POST(req):
      // A body that is not JSON at all never reaches here: liar answers 400
      // with Liar: bad-request itself. A body sent without a JSON
      // content type arrives as a plain string, and the validator says so
      // (`$: type: ... has type "string", want "object"`) rather than this
      // file having to guard for it.
      local body = req.body;

      // Every violation, each located in the instance: two JSON values in, a
      // list of strings out.
      local violations = schema.validate(order, body);

      // Only meaningful once the body has the shape the schema describes: the
      // rules below index into fields and do arithmetic on them, which a
      // malformed body has no business reaching. This is the one ordering the
      // file depends on.
      local rules = if violations != [] then [] else
        local lines = std.range(0, std.length(body.lines) - 1);
        local unknown = [
          'lines[%d]: %s is not in the catalogue' % [i, body.lines[i].sku]
          for i in lines
          if !(body.lines[i].sku in bySku)
        ];

        // Every rule after this one prices a line, so a sku we do not sell has
        // to stop here rather than be priced as null.
        if unknown != [] then unknown
        else
          local short = [
            'lines[%d]: %d of %s ordered, %d in stock' % [
              i,
              body.lines[i].qty,
              body.lines[i].sku,
              bySku[body.lines[i].sku].stock,
            ]
            for i in lines
            if body.lines[i].qty > bySku[body.lines[i].sku].stock
          ];

          local due = std.foldl(function(sum, l) sum + bySku[l.sku].priceCents * l.qty, body.lines, 0);
          local wrongTotal =
            if body.total != due then ['total is %d, the lines come to %d' % [body.total, due]] else [];

          short + wrongTotal;

      if violations != [] || rules != [] then
        // Which layer rejected it is the useful part: `schema` is what the
        // client could have caught before sending, `rules` is what only this
        // backend knows.
        errors.badRequest400('the request body is not acceptable', { schema: violations, rules: rules })
      else
        errors.created201({
          accepted: true,
          userId: body.userId,
          lines: std.length(body.lines),
          totalCents: body.total,
        }),
  },
}
