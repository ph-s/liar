// The plants operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Plant = import '../model/Plant.libsonnet';
local http = import 'liar/http.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Plant: import '../schema/Plant.json',
};

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Plant.json.
  Plant: [Plant.new(r) for r in import '../data/Plant.json'],
};

{
  '/plants': {
    // listPlants
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Plant },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addPlant
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '201': { status: 201, body: Plant.new(if std.isObject(req.body) then req.body else {}) },
      };
      local response = responses['201'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Plant, invalid: '400' },
      }, response),
  },
  '/plants/{ref}': {
    // getPlant
    GET(req):
      local responses = {
        '200': { status: 200, body: Plant.new() },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
