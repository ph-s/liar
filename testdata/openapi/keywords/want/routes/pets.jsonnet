// The pets operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Pet = import '../model/Pet.libsonnet';
local http = import 'liar/http.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Pet: schemaFiles.of('Pet'),
};

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Pet.json.
  Pet: [Pet.new(r) for r in import '../data/Pet.json'],
};

{
  '/pets': {
    // listPets
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Pet },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addPet
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '200': { status: 200, body: Pet.new(if std.isObject(req.body) then req.body else {}) },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Pet, invalid: '400' },
      }, response),
  },
}
