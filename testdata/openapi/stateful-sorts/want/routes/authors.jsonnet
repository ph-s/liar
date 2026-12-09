// The authors operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Author = import '../model/Author.libsonnet';
local http = import 'liar/http.libsonnet';

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Author.json.
  Author: [Author.new(r) for r in import '../data/Author.json'],
};

{
  '/authors': {
    // listAuthors
    // TODO(liar): order the rows by sort here.
    // TODO(liar): use direction in this answer.
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Author },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'sort', 'in': 'query', schema: { enum: ['name', 'born'], type: 'string' }, invalid: '400' },
          { name: 'direction', 'in': 'query', schema: { enum: ['asc', 'desc'], type: 'string' }, invalid: '400' },
        ],
      }, response),
  },
}
