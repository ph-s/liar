// What a request body or a record is checked against, beside the schema/ files themselves.
// liar import wrote it; it is yours to edit.
//
// The validator resolves no $ref to a file it is not handed, so of(root) hands it root's
// schema and every file in root's entry of bundles.json, each found by its $id.

local files = {
  'Audiobook.json': import '../schema/Audiobook.json',
  'Edition.json': import '../schema/Edition.json',
  'OtherEdition.json': import '../schema/OtherEdition.json',
  'Paperback.json': import '../schema/Paperback.json',
};
local bundles = import 'bundles.json';

{
  of(root):: { '$ref': '#/$defs/' + root + '.json', '$defs': { [f]: files[f] for f in bundles[root] } },
}
