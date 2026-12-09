// The search operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Book = import '../model/Book.libsonnet';
local http = import 'liar/http.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  searchBody: import '../schema/searchBody.json',
};

{
  '/search': {
    // search
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '200': { status: 200, body: {
          hits: [Book.new({}, rand.derive(0, 1))],
          total: rand.between(rand.derive(0, 2), 1, 1000),
        } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.searchBody, invalid: '400' },
      }, response),
  },
}
