// The user operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local User = import '../model/User.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  User: import '../schema/User.json',
  createUsersWithListInputBody: schemaFiles.of('createUsersWithListInputBody'),
};

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/User.json.
  User: [User.new(r) for r in import '../data/User.json'],
};

{
  '/user': {
    // createUser: Create user.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '200': { status: 200, body: User.new(if std.isObject(req.body) then req.body else {}) },
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.User, invalid: '400', nonJson: true },
      }, response),
  },
  '/user/createWithList': {
    // createUsersWithListInput: Creates list of users with given input array.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '200': { status: 200, body: User.new() },
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.createUsersWithListInputBody, invalid: '400' },
      }, response),
  },
  '/user/login': {
    // loginUser: Logs user into the system.
    // TODO(liar): use username and password in this answer.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    GET(req):
      local responses = {
        '200': { status: 200, headers: { 'X-Expires-After': '2025-01-%02dT12:00:00Z' % rand.between(rand.derive(0, 1), 1, 28), 'X-Rate-Limit': std.toString(rand.between(rand.derive(0, 2), 1, 1000)) }, body: 'string-' + rand.between(0, 1, 1000) },
        '400': http.empty(400),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/user/logout': {
    // logoutUser: Logs out current logged in user session.
    GET(req):
      local responses = {
        '200': http.empty(200),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/user/{username}': {
    // getUserByName: Get user by user name.
    // TODO(liar): when Accept asks for application/xml, answer with that type.
    GET(req):
      local found = std.get(api.index(records.User, 'username'), req.path.username);
      local responses = {
        '200': { status: 200, body: found },
        '400': http.empty(400),
        '404': http.empty(404),
        default: http.empty(500),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // updateUser: Update user resource.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    PUT(req):
      local responses = {
        '200': http.empty(200),
        '400': http.empty(400),
        '404': http.empty(404),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.User, invalid: '400', nonJson: true },
      }, response),
    // deleteUser: Delete user resource.
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    DELETE(req):
      local responses = {
        '200': http.empty(200),
        '400': http.empty(400),
        '404': http.empty(404),
        default: http.empty(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
