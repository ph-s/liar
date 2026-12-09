// The owners operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Owner = import '../model/Owner.libsonnet';
local Pet = import '../model/Pet.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  NewPet: import '../schema/NewPet.json',
  Owner: schemaFiles.ignoring(import '../schema/Owner.json', 'readOnly'),
};

{
  '/owners': {
    // listOwners
    GET(req):
      local responses = {
        '200': { status: 200, body: [Owner.new(r) for r in store.rows('Owner')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addOwner
    POST(req):
      // compute and refuse run only on a body Owner accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Owner') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Owner.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Owner: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Owner, invalid: '400', required: true },
      }, response),
  },
  '/owners/{ownerId}': {
    // getOwner
    GET(req):
      local stored = store.get('Owner', req.path.ownerId);
      local found = if stored == null then null else Owner.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'ownerId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
  '/owners/{ownerId}/pets': {
    // listOwnerPets
    GET(req):
      local responses = {
        '200': { status: 200, body: [Pet.new(r) for r in store.rows('Pet') if 'ownerId' in r && std.toString(r.ownerId) == req.path.ownerId] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'ownerId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // addOwnerPet
    POST(req):
      // compute and refuse run only on a body NewPet accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.foldl(std.objectRemoveKey, ['id', 'ownerId'], req.body) else {};
      local proposed = fields { id: store.nextId('Pet'), ownerId: std.parseInt(req.path.ownerId) };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Pet.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Pet: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'ownerId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.NewPet, invalid: '400', required: true },
      }, response),
  },
  '/owners/{ownerId}/pets/{petId}': {
    // getOwnerPet
    GET(req):
      local stored = store.get('Pet', req.path.petId);
      local found = if stored == null || !('ownerId' in stored && std.toString(stored.ownerId) == req.path.ownerId) then null else Pet.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'ownerId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
          { name: 'petId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // replaceOwnerPet
    PUT(req):
      // compute and refuse run only on a body NewPet accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local stored = store.get('Pet', req.path.petId);
      local found = if stored == null || !('ownerId' in stored && std.toString(stored.ownerId) == req.path.ownerId) then null else stored;
      local fields = if std.isObject(req.body) then std.foldl(std.objectRemoveKey, ['id', 'ownerId'], req.body) else {};
      local proposed = if found == null then fields else fields + { [k]: found[k] for k in ['id', 'ownerId'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Pet.new(rec) },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Pet: { [req.path.petId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'ownerId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
          { name: 'petId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.NewPet, invalid: '404', required: true },
      }, response),
    // deleteOwnerPet
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local stored = store.get('Pet', req.path.petId);
      local found = if stored == null || !('ownerId' in stored && std.toString(stored.ownerId) == req.path.ownerId) then null else stored;
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['204'] { store: { Pet: { [req.path.petId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'ownerId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
          { name: 'petId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
  '/owners/{ownerId}/pets/{petId}/vaccinate': {
    // vaccinatePet
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = responses['204'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'ownerId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
          { name: 'petId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
