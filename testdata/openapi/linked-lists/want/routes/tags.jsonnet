// The tags operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Tag = import '../model/Tag.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Tag.json.
  Tag: [Tag.new(r) for r in import '../data/Tag.json'],
};

{
  '/tags': {
    // listTags
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Tag },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/tags/{tagId}': {
    // getTag
    GET(req):
      local found = std.get(api.index(records.Tag, 'id'), req.path.tagId);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'tagId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
