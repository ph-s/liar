// The books operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local schemaFiles = import '../lib/schemas.libsonnet';
local Book = import '../model/Book.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';
local url = import 'liar/url.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Book: schemaFiles.of('Book'),
};

{
  '/books': {
    // listBooks: Every book.
    GET(req):
      local responses = {
        '200': { status: 200, body: [Book.new(r) for r in store.rows('Book')] },
        '500': errors.at(500),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // addBook
    POST(req):
      // compute and refuse run only on a body Book accepts; one that breaks it is answered '422' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = fields + (if 'id' in fields then {} else { id: store.nextId('Book') });
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString(rec.id)) }, body: Book.new(rec) },
        '422': errors.at(422),
      };
      local response = if refused != null then responses[refused] else responses['201'] { store: { Book: { [std.toString(rec.id)]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.Book, invalid: '422', required: true },
      }, response),
  },
  '/books/{book_id}': {
    // getBook
    GET(req):
      local stored = store.get('Book', req.path.book_id);
      local found = if stored == null then null else Book.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': errors.at(404),
        default: errors.at(500),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // deleteBook
    DELETE(req):
      // To turn the request down, return a declared status from refuse.
      local refuse(rec) = null;
      local found = store.get('Book', req.path.book_id);
      local refused = refuse(found);
      local responses = {
        '204': { status: 204, body: null },
        '404': errors.at(404),
      };
      local response = if found == null then responses['404'] else if refused != null then responses[refused] else responses['204'] { store: { Book: { [req.path.book_id]: null } } };
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/books/{id}/cover.png': {
    // getCover
    GET(req):
      local responses = {
        '200': http.empty(200),
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
