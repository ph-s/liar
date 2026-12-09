// The logs operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Log = import '../model/Log.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Log: schemaFiles.ignoring(import '../schema/Log.json', 'readOnly'),
};

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Log.json.
  Log: [Log.new(r) for r in import '../data/Log.json'],
};

{
  '/logs': {
    // listLogs
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Log },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addLog
    POST(req):
      local responses = {
        '201': { status: 201, body: Log.new(if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {}) },
      };
      local response = responses['201'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Log, invalid: '400' },
      }, response),
  },
  '/logs/{logId}': {
    // getLog
    GET(req):
      local found = std.get(api.index(records.Log, 'id'), req.path.logId);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'logId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
