// The books operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local errors = import '../lib/errors.jsonnet';
local Book = import '../model/Book.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  Search: import '../schema/Search.json',
};

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Book.json.
  Book: [Book.new(r) for r in import '../data/Book.json'],
};

{
  '/books': {
    // listBooks
    GET(req):
      local responses = {
        '200': { status: 200, body: api.filter(records.Book, req, 'author') },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // searchBooks
    QUERY(req):
      local responses = {
        '200': { status: 200, body: [Book.new()] },
        '422': errors.at(422, 'not a search') + { headers: { 'Content-Type': 'application/problem+json' } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
        params: [
          { name: 'q', 'in': 'querystring', fields: { page: 'integer', tag: { items: 'string' } }, schema: { properties: { page: { minimum: 1, type: 'integer' }, tag: { items: { minLength: 2, type: 'string' }, type: 'array' } }, type: 'object' }, invalid: '422' },
        ],
        requestBody: { schema: schemas.Search, invalid: '422', required: true },
      }, response),
    // purgeBooks
    PURGE(req):
      local responses = {
        '204': { status: 204, body: null },
      };
      local response = responses['204'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/books/{isbn}': {
    // getBook
    GET(req):
      local found = std.get(api.index(records.Book, 'isbn'), req.path.isbn);
      local responses = {
        '200': { status: 200, body: found },
        '404': errors.at(404, 'no such book') + { headers: { 'Content-Type': 'application/problem+json' } },
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // lockBook
    LOCK(req):
      local responses = {
        '200': { status: 200, body: {
          locked: true,
        } },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
