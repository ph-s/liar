// The categories operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Category = import '../model/Category.libsonnet';
local http = import 'liar/http.libsonnet';

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Category.json.
  Category: [Category.new(r) for r in import '../data/Category.json'],
};

{
  '/categories': {
    // get_categories
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Category },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
