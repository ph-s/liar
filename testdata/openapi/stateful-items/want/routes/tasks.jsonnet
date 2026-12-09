// The tasks operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Task = import '../model/Task.libsonnet';
local TaskEnvelope = import '../model/TaskEnvelope.libsonnet';
local TaskList = import '../model/TaskList.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Task: schemaFiles.ignoring(import '../schema/Task.json', 'readOnly'),
};

{
  '/tasks': {
    // listTasks
    GET(req):
      local responses = {
        '200': { status: 200, body: TaskList.new() + { data: [Task.new(r) for r in store.rows('Task')] } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addTask
    POST(req):
      // compute and refuse run only on a body Task accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = { done: false } + fields + { id: store.nextId('Task') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: TaskEnvelope.new() + { data: Task.new(rec) } },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Task: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Task, invalid: '400' },
      }, response),
  },
  '/tasks/{taskId}': {
    // getTask
    GET(req):
      local stored = store.get('Task', req.path.taskId);
      local found = if stored == null then null else Task.new(stored);
      local responses = {
        '200': { status: 200, body: TaskEnvelope.new() + { data: found } },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'taskId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
    // updateTask
    PATCH(req):
      // compute and refuse run only on a body Task accepts; one that breaks it is answered '404' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Task', req.path.taskId);
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = if found == null then std.mergePatch(found, fields) else std.mergePatch(found, fields) + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: TaskEnvelope.new() + { data: Task.new(rec) } },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['200'] { store: { Task: { [req.path.taskId]: rec } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'taskId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
        requestBody: { schema: schemas.Task, invalid: '404' },
      }, response),
    // deleteTask
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Task', req.path.taskId);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['204'] { store: { Task: { [req.path.taskId]: null } } };
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'taskId', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
