// The pet operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local ApiResponse = import '../model/ApiResponse.libsonnet';
local Pet = import '../model/Pet.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Pet: schemaFiles.of('Pet'),
};

{
  '/pet': {
    // addPet: Add a new pet to the store.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    POST(req):
      // Set computed fields here.
      local compute(rec) = rec;
      // TODO(liar): when the request should get '422' (Validation exception), return it.
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields + (if 'id' in fields then {} else { id: store.nextId('Pet') });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Pet.new(rec) },
        '400': http.empty(400),
        '422': http.empty(422),
        default: http.empty(500),
      };
      local response = if refused != null then responses[refused] else responses['200'] { store: { Pet: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Pet, invalid: '400', required: true, nonJson: true },
      }, response),
    // updatePet: Update an existing pet.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    PUT(req):
      // Set computed fields here.
      local compute(rec) = rec;
      // TODO(liar): when the request should get '422' (Validation exception), return it.
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local found = if 'id' in fields then store.get('Pet', std.toString(fields.id)) else null;
      local proposed = if found == null then fields else fields + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Pet.new(rec) },
        '400': http.empty(400),
        '404': http.empty(404),
        '422': http.empty(422),
        default: http.empty(500),
      };
      local response = if 'id' in fields && found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: if found == null then {} else { Pet: { [std.toString(found.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Pet, invalid: '400', required: true, nonJson: true },
      }, response),
  },
  '/pet/findByStatus': {
    // findPetsByStatus: Finds Pets by status.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    GET(req):
      local responses = {
        '200': { status: 200, body: api.filter([Pet.new(r) for r in store.rows('Pet')], req, 'status') },
        '400': http.empty(400),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'status', 'in': 'query', required: true, schema: { default: 'available', enum: ['available', 'pending', 'sold'], type: 'string' }, invalid: '400' },
        ],
      }, response),
  },
  '/pet/findByTags': {
    // findPetsByTags: Finds Pets by tags.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    GET(req):
      local responses = {
        '200': { status: 200, body: api.filter([Pet.new(r) for r in store.rows('Pet')], req, { name: 'tags', explode: true }) },
        '400': http.empty(400),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'tags', 'in': 'query', required: true, items: 'string', explode: true, schema: { items: { type: 'string' }, type: 'array' }, invalid: '400' },
        ],
      }, response),
  },
  '/pet/{petId}': {
    // getPetById: Find pet by ID.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    GET(req):
      local stored = store.get('Pet', req.path.petId);
      local found = if stored == null then null else Pet.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '400': http.empty(400),
        '404': http.empty(404),
        default: http.empty(500),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'petId', 'in': 'path', type: 'integer', schema: { format: 'int64', type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // updatePetWithForm: Updates a pet in the store with form data.
    // TODO(liar): use name and status in this answer.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '200': { status: 200, body: Pet.new() },
        '400': http.empty(400),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'petId', 'in': 'path', type: 'integer', schema: { format: 'int64', type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // deletePet: Deletes a pet.
    // TODO(liar): use the api_key header in this answer.
    DELETE(req):
      // TODO(liar): when invalid pet value, return '400'.
      local refuse(rec) = null;
      local found = store.get('Pet', req.path.petId);
      local refused = refuse(found);
      local responses = {
        '200': http.empty(200),
        '400': http.empty(400),
        default: http.empty(500),
      };
      local response = if found == null then responses.default { status: 404 } else if refused != null then responses[refused] else responses['200'] { store: { Pet: { [req.path.petId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'petId', 'in': 'path', type: 'integer', schema: { format: 'int64', type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
  '/pet/{petId}/uploadImage': {
    // uploadFile: Uploads an image.
    // TODO(liar): use additionalMetadata in this answer.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '200': { status: 200, body: ApiResponse.new() },
        '400': http.empty(400),
        '404': http.empty(404),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'petId', 'in': 'path', type: 'integer', schema: { format: 'int64', type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
