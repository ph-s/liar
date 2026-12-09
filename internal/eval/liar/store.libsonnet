// The data clients have written, for a route that handles it itself. What `api.stored` and its
// combinators do for the common CRUD shape is built from these, and a route the combinators do
// not cover is written with them:
//
//   local store = import 'liar/store.libsonnet';
//   { '/tickets': { POST(req):
//       local id = store.nextId('tickets');
//       { status: 201, body: { id: id }, store: { tickets: { [std.toString(id)]: { id: id } } } } } }
//
// Every function takes a collection's name and is answered in Go from the collection as it
// stands. `req.store` is the same data as a plain object, for a route that reads it with std;
// `rows` and `nextId` do not take that object, since converting a large collection to Jsonnet
// values whole costs most of a request and a by-name call never does.
//
// The bare `store` and `store.list` natives have no member here: `req.store` and `api.list` are
// how a route reads them, and the natives themselves can change beneath those.
//
// This ships inside the binary as `import 'liar/store.libsonnet'` and is optional, like the other
// libraries.

// A name is the one form these take. An object such as `req.store.orders` is refused with the
// call that works, rather than read slowly in Jsonnet: one way to call each, and it is the fast one.
local nameOf(fn, coll) =
  if std.isString(coll) then coll
  else error "store.%s takes the name of a collection, such as store.%s('orders'), not %s" % [fn, fn, std.type(coll)];

{
  // One more than the largest integer key the collection holds or has held since the data was
  // seeded or reset, or 1 for none, so a key freed by a delete at the top is not minted again. The
  // route calls it on the snapshot it was handed, and the server commits the write only if
  // nothing else committed meanwhile, so two requests cannot both mint the same id.
  nextId(name):: std.native('store.nextId')(nameOf('nextId', name)),

  // A collection's records as an array, in key order: numeric when every key is an integer,
  // because an object's own order is the strings' ('10' before '2').
  rows(name):: std.native('store.rows')(nameOf('rows', name)),

  // One record of a stored collection by key, or null: a stored record is never null, so null is
  // unambiguous.
  get(name, key):: std.native('store.get')(name, key),

  // The write that puts every collection back to `initial`, for a reset route:
  //   '/_reset': { POST(req): { status: 204, body: null, store: store.resetTo(req.store, $.store) } }
  resetTo(current, initial)::
    { [c]: { [k]: null for k in std.objectFields(current[c]) } + initial[c] for c in std.objectFields(initial) },
}
