// What a request body or a record is checked against, beside the schema/ files themselves.
// liar import wrote it; it is yours to edit.
//
// The validator resolves no $ref to a file it is not handed, so of(root) hands it root's
// schema and every file in root's entry of bundles.json, each found by its $id.

local files = {
  'Basket.json': import '../schema/Basket.json',
  'Item.json': import '../schema/Item.json',
  'NewBasket.json': import '../schema/NewBasket.json',
  'NewItem.json': import '../schema/NewItem.json',
  'NewShipping.json': import '../schema/NewShipping.json',
  'Shipping.json': import '../schema/Shipping.json',
};
local bundles = import 'bundles.json';

{
  of(root):: { '$ref': '#/$defs/' + root + '.json', '$defs': { [f]: files[f] for f in bundles[root] } },
}
