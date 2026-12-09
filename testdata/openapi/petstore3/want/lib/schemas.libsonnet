// What a request body or a record is checked against, beside the schema/ files themselves.
// liar import wrote it; it is yours to edit.
//
// The validator resolves no $ref to a file it is not handed, so of(root) hands it root's
// schema and every file in root's entry of bundles.json, each found by its $id.

local files = {
  'Category.json': import '../schema/Category.json',
  'Pet.json': import '../schema/Pet.json',
  'Tag.json': import '../schema/Tag.json',
  'User.json': import '../schema/User.json',
  'createUsersWithListInputBody.json': import '../schema/createUsersWithListInputBody.json',
};
local bundles = import 'bundles.json';

{
  of(root):: { '$ref': '#/$defs/' + root + '.json', '$defs': { [f]: files[f] for f in bundles[root] } },
}
