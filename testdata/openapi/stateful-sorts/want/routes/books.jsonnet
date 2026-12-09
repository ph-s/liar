// The books operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local schemaFiles = import '../lib/schemas.libsonnet';
local Book = import '../model/Book.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Book: schemaFiles.ignoring(import '../schema/Book.json', 'readOnly'),
};

{
  '/books': {
    // listBooks
    GET(req):
      local responses = {
        '200': { status: 200, body: api.sort([Book.new(r) for r in store.rows('Book')], req, { default: '-year', key: 'id', param: 'sort' }) },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'sort', 'in': 'query', schema: { default: '-year', enum: ['title', '-title', 'year', '-year'], type: 'string' }, invalid: '400' },
        ],
      }, response),
    // addBook
    POST(req):
      // compute and refuse run only on a body Book accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then std.objectRemoveKey(req.body, 'id') else {};
      local proposed = fields { id: store.nextId('Book') };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Book.new(rec) },
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Book: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Book, invalid: '400' },
      }, response),
  },
  '/books/{id}': {
    // get_books_id
    GET(req):
      local stored = store.get('Book', req.path.id);
      local found = if stored == null then null else Book.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'id', 'in': 'path', type: 'integer', schema: { type: 'integer' }, invalid: '404' },
        ],
      }, response),
  },
}
