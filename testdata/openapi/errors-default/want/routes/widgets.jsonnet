// The widgets operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local Widget = import '../model/Widget.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Widget.json.
  Widget: [Widget.new(r) for r in import '../data/Widget.json'],
};

{
  '/widgets': {
    // listWidgets
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Widget },
        default: errors.at(500, 'an error'),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/widgets/{id}': {
    // getWidget
    GET(req):
      local found = std.get(api.index(records.Widget, 'id'), req.path.id);
      local responses = {
        '200': { status: 200, body: found },
        default: errors.at(500, 'an error'),
      };
      local response = if found == null then responses.default { status: 404 } else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'id', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
