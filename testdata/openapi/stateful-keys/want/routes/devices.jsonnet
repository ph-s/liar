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
local url = import 'liar/url.libsonnet';
local uuid = import 'liar/uuid.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Device: schemaFiles.ignoring(import '../schema/Device.json', 'readOnly'),
};

// A uuid no record of the collection holds, seeded by the record a create was sent, so the
// same requests mint the same ones.
local freshUuid(collection, fields, n=0) =
  local u = uuid.v4(collection + ':' + std.manifestJsonMinified(fields) + ':' + n);
  if store.get(collection, u) == null then u else freshUuid(collection, fields, n + 1);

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
    POST(req):
      // compute and refuse run only on a body Device accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: freshUuid('Device', fields) };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Device.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Device: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Device, invalid: '400' },
      }, response),
  },
  '/devices/{deviceId}': {
    // getDevice
    GET(req):
      local stored = store.get('Device', req.path.deviceId);
      local found = if stored == null then null else Device.new(stored);
      local responses = {
        '200': { status: 200, body: found },
      };
      local response = if found == null then http.empty(404) else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // deleteDevice
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Device', req.path.deviceId);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = if found == null then http.empty(404) else if refused != null then responses[refused] else responses['204'] { store: { Device: { [req.path.deviceId]: null } } };
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
