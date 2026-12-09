// Static routes, built once per evaluator, that read what changes between
// requests, beside the same reads written as functions.
local store = import 'liar/store.libsonnet';
local time = import 'liar/time.libsonnet';

{
  store:: { users: { '1': { id: 1 } } },

  '/users': {
    GET: { body: store.rows('users') },
    POST(req): { status: 201, body: req.body, store: { users: { [std.toString(req.body.id)]: req.body } } },
  },
  '/users-now': { GET(req): { body: store.rows('users') } },
  '/stamp': { GET: { body: { at: time.now() } } },
  '/stamp-now': { GET(req): { body: { at: time.now() } } },
}
