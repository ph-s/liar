// The fleet-vehicles operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local schemaFiles = import '../lib/schemas.libsonnet';
local Vehicle = import '../model/Vehicle.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Vehicle: schemaFiles.of('Vehicle'),
  recordTripsBody: schemaFiles.of('recordTripsBody'),
};

{
  '/vehicles': {
    // listVehicles
    GET(req):
      local rows = api.filter([Vehicle.new(r) for r in store.rows('Vehicle')], req, 'kind');
      local page = api.page(rows, req, { default: null, size: 'limit', style: 'offset' });
      local responses = {
        '200': { status: 200, body: page.items },
        '503': errors.at(503, 'down'),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'kind', 'in': 'query', schema: { enum: ['car', 'van', 'truck'], type: 'string' }, invalid: '400' },
          { name: 'limit', 'in': 'query', type: 'integer', schema: { type: 'integer' }, invalid: '400' },
        ],
      }, response),
    // addVehicle
    POST(req):
      // compute and refuse run only on a body Vehicle accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields + (if 'vin' in fields then {} else { vin: std.toString(store.nextId('Vehicle')) });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.vin)) }, body: Vehicle.new(rec) },
        '400': errors.at(400, 'rejected') + { headers: { 'Content-Type': 'application/problem+json' } },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Vehicle: { [std.toString(rec.vin)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Vehicle, invalid: '400', required: true },
      }, response),
  },
  '/vehicles/{vin}': {
    // getVehicle
    GET(req):
      local stored = store.get('Vehicle', req.path.vin);
      local found = if stored == null then null else Vehicle.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/vehicles/{vin}/trips': {
    // recordTrips
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    PUT(req):
      local responses = {
        '204': { status: 204, body: null },
        '422': errors.at(422, 'a trip is wrong'),
      };
      local response = responses['204'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.recordTripsBody, invalid: '422', required: true },
      }, response),
  },
}
