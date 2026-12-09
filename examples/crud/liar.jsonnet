// A mock that remembers. A write is answered, kept in memory, and seen by the
// next read; restarting liar puts the data back to what `store::` says below.
// Nothing is written to disk.
local api = import 'liar/api.libsonnet';
local errors = import 'liar/errors.libsonnet';
local store = import 'liar/store.libsonnet';

// A stored document: the collection `tasks` of the store below, whose records
// are identified by their `id`. `transform` reshapes what a client sent before
// it is stored: here, every new task starts open.
local tasks = api.stored('tasks', transform=function(req, body) { status: 'open' } + body);

{
  // What the data is when liar starts. Hidden (`::`), so it is not a route.
  // Each collection is an object mapping a record's key to the record;
  // api.index builds that from an array of rows.
  store:: { tasks: api.index(import 'data/tasks.json', 'id') },

  // GET lists, filtered by ?status= and paginated; POST adds a task and answers
  // 201 with it, `id` minted. The POST is written out so it can refuse a task
  // with no title before delegating to the same create the library offers.
  '/tasks': api.list(tasks, 'status') + {
    POST(req):
      if !std.isObject(req.body) || !('title' in req.body) || req.body.title == '' then
        errors.unprocessableContent422('title is required', { field: 'title' })
      else api.create(tasks).POST(req),
  },

  // One task: read, replace (PUT), merge-patch (PATCH) and delete, each a 404
  // when there is no such task.
  '/tasks/{id}': api.one(tasks) + api.replace(tasks) + api.patch(tasks) + api.remove(tasks),

  // Anything else a write can mean is a route that returns `store`: the
  // collections it changes, keyed by record, written together or not at all.
  '/tasks/{id}/complete': {
    POST(req):
      local task = store.get('tasks', req.path.id);
      if task == null then errors.notFound404(req.path.id)
      else
        local done = task { status: 'done' };
        { body: done, store: { tasks: { [req.path.id]: done } } },
  },

  // Managing the data is a route like any other: this one puts every
  // collection back to what it was at startup.
  '/reset': {
    POST(req): { status: 204, body: null, store: store.resetTo(req.store, $.store) },
  },
}
