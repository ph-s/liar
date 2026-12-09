// What a request body or a record is checked against, beside the schema/ files themselves.
// liar import wrote it; it is yours to edit.
//
// The validator resolves no $ref to a file it is not handed, so of(root) hands it root's
// schema and every file in root's entry of bundles.json, each found by its $id.

local files = {
  'Depot.json': import '../schema/Depot.json',
  'Region.json': import '../schema/Region.json',
  'Trip.json': import '../schema/Trip.json',
  'Vehicle.json': import '../schema/Vehicle.json',
  'recordTripsBody.json': import '../schema/recordTripsBody.json',
};
local bundles = import 'bundles.json';

{
  of(root):: { '$ref': '#/$defs/' + root + '.json', '$defs': { [f]: files[f] for f in bundles[root] } },
}
