// What a request body or a record is checked against, beside the schema/ files themselves.
// liar import wrote it; it is yours to edit.
//
// The validator resolves no $ref to a file it is not handed, so of(root) hands it root's
// schema and every file in root's entry of bundles.json, each found by its $id.

local files = {
  'Category.json': import '../schema/Category.json',
  'Customer.json': import '../schema/Customer.json',
  'Order.json': import '../schema/Order.json',
  'OrderCreate.json': import '../schema/OrderCreate.json',
  'OrderLine.json': import '../schema/OrderLine.json',
  'OrderLineCreate.json': import '../schema/OrderLineCreate.json',
  'OrderStatus.json': import '../schema/OrderStatus.json',
  'OrderUpdate.json': import '../schema/OrderUpdate.json',
  'Product.json': import '../schema/Product.json',
  'Tier.json': import '../schema/Tier.json',
};
local bundles = import 'bundles.json';

{
  of(root):: { '$ref': '#/$defs/' + root + '.json', '$defs': { [f]: files[f] for f in bundles[root] } },
}
