// The settings operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Settings = import '../model/Settings.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Settings: import '../schema/Settings.json',
};

{
  '/settings': {
    // getSettings
    GET(req):
      local stored = store.get('Settings', '/settings');
      local found = if stored == null then null else Settings.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // replaceSettings
    PUT(req):
      // compute and refuse run only on a body Settings accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Settings', '/settings');
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields;
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Settings.new(rec) },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['200'] { store: { Settings: { '/settings': rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Settings, invalid: '400' },
      }, response),
    // updateSettings
    PATCH(req):
      // compute and refuse run only on a body Settings accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Settings', '/settings');
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = std.mergePatch(found, fields);
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Settings.new(rec) },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['200'] { store: { Settings: { '/settings': rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Settings, invalid: '400' },
      }, response),
  },
}
