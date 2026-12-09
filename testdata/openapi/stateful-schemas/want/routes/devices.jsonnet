// The devices operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Device = import '../model/Device.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Device: schemaFiles.ignoring(schemaFiles.of('Device'), 'readOnly'),
  addDeviceBody: import '../schema/addDeviceBody.json',
};

{
  '/devices': {
    // listDevices
    GET(req):
      local responses = {
        '200': { status: 200, body: [Device.new(r) for r in store.rows('Device')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addDevice
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '201': { status: 201, body: Device.new() },
      };
      local response = responses['201'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.addDeviceBody, invalid: '400' },
      }, response),
  },
  '/devices/{deviceId}': {
    // getDevice
    GET(req):
      local stored = store.get('Device', req.path.deviceId);
      local found = if stored == null then null else Device.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'deviceId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // replaceDevice
    PUT(req):
      // compute and refuse run only on a body Device accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Device', req.path.deviceId);
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = if found == null then fields else fields + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Device.new(rec) },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Device: { [req.path.deviceId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'deviceId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.Device, invalid: '404' },
      }, response),
  },
}
