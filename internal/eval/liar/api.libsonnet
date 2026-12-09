// The router as a table: each entry is one of these combinators over a
// document (`{ rows, key }`, an array of objects and the name of the property
// that identifies one), and each returns { GET(req): ... }, the same
// method-keyed shape a hand-written handler has. The get / 404 / paginate /
// filter mechanics live here, once, so a liar file reads top to bottom as the
// API surface and nothing else.
//
//   local api = import 'liar/api.libsonnet';
//   local users = { rows: import 'data/users.json', key: 'id' };
//   { '/users': api.list(users), '/users/{id}': api.one(users) }
//
// A document can instead be backed by the data clients write, `api.stored`, and
// then the same `list` and `one` read it, and `create`, `replace`, `patch` and
// `remove` write it. Method maps compose with +, each combinator owning one
// method:
//
//   local users = api.stored('users');
//   {
//     store:: { users: api.index(import 'data/users.json', 'id') },
//     '/users': api.list(users) + api.create(users),
//     '/users/{id}': api.one(users) + api.replace(users) + api.patch(users) + api.remove(users),
//   }
//
// The `store::` field, hidden so it is not a route, is what the data starts as
// and what a restart returns to: each collection is an object mapping a record's
// key to the record. A document read from it cannot be indexed once per VM the
// way a static one is, since it changes between requests, so `list` and `one`
// over a stored document read the collection as they find it. A route the
// combinators do not cover reads and writes the data with `liar/store.libsonnet`.
//
// A handler that lists rows of its own builds the answer from the pieces `list`
// is built from: `filter`, `sort` and `page`, with `link` and `linkHeader` for
// the pages either side. A mock `liar import` writes calls the same ones.
//
// This ships inside the binary as `import 'liar/api.libsonnet'` and is
// optional: a router that imports nothing serves as it always did. To change a
// combinator, copy this file into your project's lib/ and point the one import
// at the copy.
//
// Three spellings are slow enough to matter and are avoided throughout, because
// nothing about any of them looks wrong in the source. Formatting a field per
// row ('%s' % r.id, over ten thousand rows) is about a hundred times slower than
// comparing values, so the request's side is converted once instead. Asking each
// row whether it has a field (`f in r`) costs several times the comparison it
// guards, so it is asked once per VM. And a lookup index is built once per VM,
// beside the route and not inside GET, so it is not rebuilt per request. Copy
// these habits into a handler of your own.
local errors = import 'liar/errors.libsonnet';
local store = import 'liar/store.libsonnet';

local defaultLimit = 20;

// A decimal integer with an optional minus sign. Written out because a query
// value reaches here as a string and std.parseInt raises on anything else.
local isInteger(s) =
  local digits = if std.startsWith(s, '-') then s[1:] else s;
  std.length(digits) > 0 && std.all([std.member('0123456789', c) for c in std.stringChars(digits)]);

// At most this many digits, leading zeros aside: std.parseInt raises past a
// 64-bit integer, and 15 digits stay exact as a Jsonnet number. A page that
// size is every row there is.
local maxDigits = 15;
local tooLong(s) =
  std.length(std.lstripChars(if std.startsWith(s, '-') then s[1:] else s, '0')) > maxDigits;

// The query parameter `name` read as an integer: { value }, null when the
// request does not send it, or { bad }, the 400 that names it.
local intParam(query, name) =
  if name == null || !(name in query) then { value: null, bad: null }
  else
    local s = query[name];
    local why =
      if !isInteger(s) then '?%s=%s is not an integer' % [name, std.escapeStringJson(s)]
      else if tooLong(s) then '?%s=%s is too long: an integer of at most %d digits' % [name, std.escapeStringJson(s), maxDigits]
      else null;
    if why != null then { value: null, bad: errors.badRequest400(why, { param: name }) }
    else { value: std.parseInt(s), bad: null };

// req itself, checked: page, filter and sort read the request, and a caller
// that hands them req.query gets an error saying so rather than a missing
// field deep in the library.
local request(fn, req) =
  if std.isObject(req) && 'query' in req then req
  else error 'liar/api.libsonnet: %s takes the request, req, not %s' % [fn, std.manifestJsonMinified(req)];

local styles = ['offset', 'page', 'cursor', 'token', 'none'];

// A page of rows as the request asks for one. `by` names the query parameters
// the API pages by; left out, it is `?limit=` and `?offset=`, 20 rows a page.
// `by.style` is offset (`size`, `offset`), page (`page` counted from `base`,
// 1 unless given, and `size`), cursor (the record whose `key`, 'id' unless
// given, the `after` or `before` parameter names) or token (an offset in
// `token`), or none, every row as one page. A size the request leaves out is
// `by.default`, 20 unless given, or every row when it is null.
//
// The answer is { items, total, hasMore, size, offset, page, next, prev,
// nextToken, prevToken, invalid }: size the page's size as asked, offset the
// index of its first row as asked, page its number in the page style; next and
// prev the query parameters that ask for the pages either side, or null, with
// nextToken and prevToken the cursor or token each holds.
//
// A malformed number does not end the request here: it is read as if it were
// not sent, and `invalid` holds the 400 naming it, for the caller to answer.
// Returning the 400 in place of the page was rejected: a route that answers
// from the page on a status it did not check (a generated route under
// `Prefer: code=`) would fail on a missing field instead.
//
// The window follows store.list in Go: a negative offset starts at the first
// row, one past the end is an empty page, and a negative size is every row
// from the start on.
local page(rows, request_, by={}) =
  local req = request('page', request_);
  local p = { style: 'offset', default: defaultLimit }
            // The names list reads, only for a `by` that names no style: one that
            // does names every parameter its API pages by, and no other is read.
            + (if 'style' in by then {} else { size: 'limit', offset: 'offset' })
            + by;
  local style = p.style;
  local n = std.length(rows);
  local named(k) = std.get(p, k);
  local ints = { [k]: intParam(req.query, named(k)) for k in ['size', 'offset', 'page', 'token'] };
  local invalid = std.foldr(function(k, first) if ints[k].bad != null then ints[k].bad else first, ['size', 'offset', 'page', 'token'], null);
  local asked(k, d) = if ints[k].value != null then ints[k].value else d;
  local text(k) = if named(k) != null && named(k) in req.query then req.query[named(k)] else null;
  local size = asked('size', if p.default == null then n else p.default);
  local take = if size < 0 then n else size;
  local base = std.get(p, 'base', 1);
  local keyOf(r) = std.toString(std.get(r, std.get(p, 'key', 'id')));
  local at(k) = local hits = [i for i in std.range(0, n - 1) if keyOf(rows[i]) == k]; if hits == [] then null else hits[0];
  local window =
    if style == 'none' then { start: 0, end: n }
    else if style == 'offset' then { start: asked('offset', 0), end: std.max(0, self.start) + take }
    else if style == 'page' then { start: std.max(0, asked('page', base) - base) * take, end: self.start + take }
    else if style == 'token' then { start: std.max(0, asked('token', 0)), end: self.start + take }
    else if style == 'cursor' && text('after') != null then
      local i = at(text('after'));
      { start: if i == null then n else i + 1, end: self.start + take }
    else if style == 'cursor' && text('before') != null then
      local i = at(text('before'));
      local end = if i == null then 0 else i;
      { start: std.max(0, end - take), end: end }
    else if style == 'cursor' then { start: 0, end: take }
    else error 'liar/api.libsonnet: page: style is one of %s, not %s' % [std.join(', ', styles), std.manifestJsonMinified(style)];
  local start = std.max(0, std.min(window.start, n));
  local end = std.min(std.max(window.end, start), n);
  local around(next) =
    local from = if next then end else std.max(0, start - take);
    if take <= 0 || next && end >= n || !next && start <= 0 then null
    else if style == 'offset' && named('offset') != null then { [p.offset]: from }
    else if style == 'page' && named('page') != null then { [p.page]: std.floor(from / take) + base }
    else if style == 'token' && named('token') != null then { [p.token]: std.toString(from) }
    else if style == 'cursor' && next && named('after') != null then { [p.after]: keyOf(rows[end - 1]) }
    else if style == 'cursor' && !next && named('before') != null then { [p.before]: keyOf(rows[start]) }
    else null;
  local token(q) = if q == null || !(style == 'token' || style == 'cursor') then null else q[std.objectFields(q)[0]];
  {
    items: rows[start:end],
    total: n,
    hasMore: end < n,
    size: size,
    offset: window.start,
    page: if style == 'page' then std.floor(window.start / std.max(1, take)) + base else null,
    next: around(true),
    prev: around(false),
    nextToken: token(self.next),
    prevToken: token(self.prev),
    invalid: invalid,
  };

// The { total, limit, offset, items } body `list` answers, or the 400 for a
// malformed ?limit= or ?offset=.
local listBody(p) =
  if p.invalid != null then p.invalid
  else { body: { total: p.total, limit: p.size, offset: p.offset, items: p.items } };

// The values a query parameter of `params` was sent as, each with what it
// may mean (std.native('api.readings'), the reading store.list shares), or
// null when the request does not send it. A parameter is its name, or for an
// array { name, explode: true } when its values are sent as repeated keys
// (?tags=a&tags=b), or { name, delimiter } when they are one value (?tags=a,b).
local sent(req, param) =
  local name = if std.isString(param) then param else param.name;
  if !(name in req.query) then null
  else
    local raw =
      if std.isString(param) then [req.query[name]]
      else if std.get(param, 'explode', false) then std.get(std.get(req, 'queryAll', {}), name, [req.query[name]])
      else if 'delimiter' in param then std.split(req.query[name], param.delimiter)
      else [req.query[name]];
    { name: name, values: std.flattenArrays([std.native('api.readings')(v) for v in raw]) };

// The rows whose field `name` holds one of `values`, or, where the field is a
// list, one of whose items does: an item that is an object matches by any of
// its fields that holds no object or list, so ?tags=a finds a row tagged
// { name: 'a' }.
//
// `complete` says whether every row carries the field. Asking a row whether it
// does (`name in r`) costs more per row than the comparison itself, so `list`
// decides it once per VM and a filter over rows that all have the field pays
// only for the comparison. Left null, it is worked out here, on every call.
local matching(rows, name, values, complete=null) =
  local every = if complete == null then std.length([r for r in rows if !(name in r)]) == 0 else complete;
  local scalar(v) = !std.isObject(v) && !std.isArray(v);
  local item(v) =
    if std.isObject(v) then std.any([scalar(v[k]) && std.member(values, v[k]) for k in std.objectFields(v)])
    else std.member(values, v);
  local inList(v) = std.isArray(v) && std.any([item(e) for e in v]);
  // At most three readings, compared one by one: std.member costs a function
  // call per row. A reading repeated in place of a missing one compares the
  // same. The list test runs only on a row the comparison did not match.
  if std.length(values) <= 3 then
    local a = values[0];
    local b = values[std.min(1, std.length(values) - 1)];
    local c = values[std.length(values) - 1];
    if every then [r for r in rows if r[name] == a || r[name] == b || r[name] == c || inList(r[name])]
    else [r for r in rows if name in r && (r[name] == a || r[name] == b || r[name] == c || inList(r[name]))]
  else [r for r in rows if name in r && (std.member(values, r[name]) || inList(r[name]))];

// The rows that match every parameter of `params` the request sends, each by
// the field of the same name: one parameter, or an array of them.
local filter(rows, request_, params) =
  local req = request('filter', request_);
  std.foldl(
    function(kept, param)
      local s = sent(req, param);
      if s == null then kept else matching(kept, s.name, s.values),
    if std.isArray(params) then params else [params],
    rows,
  );

// rows sorted by `by`, one key or an array of keys compared in order. A key is
// a field name, ascending; '-' and the name, descending; a function of a row,
// ascending; or { key: a name or a function, desc: true }, which is also how
// to name a field that starts with '-'.
//
// Stable: rows that compare equal on every key keep the order they came in.
// End with a field that is unique, such as the id, for an order that does not
// depend on that.
//
// std.sort takes one key function and no direction, so this sorts once per
// key, the last key first, each pass stable; a descending pass is a stable
// ascending sort between two reversals, which keeps equal rows in order.
local sortBy(rows, by) =
  local field(name) = function(r)
    if std.isObject(r) && name in r then r[name]
    else error 'liar/api.libsonnet: sortBy: a row has no field %s: %s' % [std.escapeStringJson(name), std.manifestJsonMinified(r)];
  local keyOf(k) =
    if std.isString(k) && std.startsWith(k, '-') then { f: field(k[1:]), desc: true }
    else if std.isString(k) then { f: field(k), desc: false }
    else if std.isFunction(k) then { f: k, desc: false }
    else if std.isObject(k) && 'key' in k && (std.isString(k.key) || std.isFunction(k.key)) then
      { f: if std.isString(k.key) then field(k.key) else k.key, desc: std.get(k, 'desc', false) }
    else error "liar/api.libsonnet: sortBy: a key is a field name, '-' and a name, a function of a row, or { key, desc }, not %s" % std.manifestJsonMinified(k);
  local pass(k, rows) =
    if k.desc then std.reverse(std.sort(std.reverse(rows), k.f)) else std.sort(rows, k.f);
  std.foldr(pass, [keyOf(k) for k in (if std.isArray(by) then by else [by])], rows);

// rows in the order the query parameter `by.param` asks for, else
// `by.default`: a field ascending, or '-' and one descending, with ties in
// ascending `by.key` when it is given. An order that names a field some row
// lacks leaves the rows as they are: the parameter is the client's, and a
// client's typo is not the router's error.
local sort(rows, request_, by) =
  local req = request('sort', request_);
  if !std.isObject(by) || !('param' in by) then
    error 'liar/api.libsonnet: sort: by is { param, default, key }, naming the query parameter at least, not %s' % std.manifestJsonMinified(by)
  else
    local asked = std.get(req.query, by.param, std.get(by, 'default'));
    local field = if asked != null && std.startsWith(asked, '-') then asked[1:] else asked;
    if asked == null || !std.all([std.isObject(r) && field in r for r in rows]) then rows
    else sortBy(rows, [asked] + (if 'key' in by then [by.key] else []));

// The link to the page `query` names: the request's own URL with query's
// parameters set, so a client follows it as given and a `format: uri` field
// holds an absolute URI. The Host header is part of the request, so the same
// request still gets the same bytes. A request that sent no Host has no
// authority to build one from, and gets the path alone. null when query is,
// so `link(req, p.next)` is null on the last page.
local link(req, query) =
  if query == null then null
  else
    local enc = (import 'liar/url.libsonnet').encode;
    local all = std.get(req, 'queryAll', {}) + { [k]: [std.toString(query[k])] for k in std.objectFields(query) };
    local pairs = [enc(k) + '=' + enc(v) for k in std.objectFields(all) for v in all[k]];
    local origin = if std.get(req, 'authority', '') == '' then '' else req.scheme + '://' + req.authority;
    origin + std.split(req.target, '?')[0] + (if pairs == [] then '' else '?' + std.join('&', pairs));

// A Link header for a page, its next and prev links as RFC 8288 writes them:
// '' on a page with neither.
local linkHeader(req, p) =
  std.join(', ', [
    '<%s>; rel="%s"' % [link(req, p[rel]), rel]
    for rel in ['next', 'prev']
    if p[rel] != null
  ]);

// rows by the string form of their key, for a lookup that is not a scan, and
// the shape a collection of `store::` has. Of two rows with one key the first
// is kept, the one a scan would find; a row that is not an object or has no
// key is left out, so a data file with a stray record still loads (an
// imported mock's data check names both).
local index(rows, key) =
  local keyOf(r) = std.toString(r[key]);
  { [keyOf(r)]: r for r in std.set([r for r in rows if std.isObject(r) && key in r], keyOf) };

// index over a document's own key. The key is checked here: over a document
// with no rows the comprehension never reads it, and a router's mistake would
// stay hidden until rows arrived.
local indexOf(doc) =
  if !('key' in doc) then
    error "liar/api.libsonnet: one needs the document's key: add `key`, the name of the property that identifies a row"
  else if !std.isString(doc.key) then
    error 'liar/api.libsonnet: one serves a row by one {id}, so `key` must name one property, not %s' % std.manifestJsonMinified(doc.key)
  else index(doc.rows, doc.key);

local isStored(doc) = std.isObject(doc) && 'stored' in doc;

// What a request writes, run through the document's `transform(req, body)` first
// if it has one: the place to stamp a field or reshape what a client sent before
// it is stored.
local incoming(doc, req) = if doc.transform == null then req.body else doc.transform(req, req.body);

// The record's own key field, held to what it was: a PUT or PATCH body cannot
// move a record to another id.
local keyOf(doc, existing, id) =
  if std.isObject(existing) && doc.key in existing then { [doc.key]: existing[doc.key] } else { [doc.key]: id };

// The path parameter that names the record, `id` unless the route calls it something else
// (`/pets/{petId}` with `param='petId'`). A name the pattern does not have is the route's mistake,
// so it is an error naming the one it has, not a 404 on every request.
local pathParam(req, param) =
  if param in req.path then req.path[param]
  else
    local names = std.objectFields(req.path);
    error 'api: the route has no path parameter %s%s' % [
      std.manifestJsonMinified(param),
      if std.length(names) == 1 then "; pass param='%s'" % names[0]
      else if names == [] then ''
      else '; its parameters are ' + std.join(', ', names),
    ];

local notAnObject = errors.badRequest400('the request body must be a JSON object');

// The shared shape of PUT and PATCH: 404 for a missing record, 400 for a body
// that is not an object, else `build(existing, body)` is stored and returned.
local update(doc, req, param, build) =
  local id = pathParam(req, param);
  local existing = store.get(doc.stored, id);
  if existing == null then errors.notFound404(id)
  else
    local body = incoming(doc, req);
    if !std.isObject(body) then notAnObject
    else
      local rec = build(existing, body) + keyOf(doc, existing, id);
      { body: rec, store: { [doc.stored]: { [id]: rec } } };

{
  // A collection: every row of `doc`, filtered and paginated by ?limit= and
  // ?offset=. `filterParam`, if set, is an optional `?<param>=` filter on the
  // row field of the same name.
  list(doc, filterParam=null)::
    if isStored(doc) then {
      // Filtered and paged in Go: only the page is converted to Jsonnet values.
      GET(req):
        local filtering = filterParam != null && filterParam in req.query;
        local limit = intParam(req.query, 'limit');
        local offset = intParam(req.query, 'offset');
        if limit.bad != null then limit.bad
        else if offset.bad != null then offset.bad
        else
          local l = if limit.value == null then defaultLimit else limit.value;
          local o = if offset.value == null then 0 else offset.value;
          local p = std.native('store.list')(
            doc.stored,
            if filtering then filterParam else null,
            if filtering then req.query[filterParam] else null,
            o,
            l,
          );
          { body: { total: p.total, limit: l, offset: o, items: p.items } },
    } else {
      // Decided once per VM, beside the route and not inside GET, and only when a
      // request first filters.
      local complete = filterParam == null || std.length([r for r in doc.rows if !(filterParam in r)]) == 0,

      GET(req):
        local s = if filterParam == null then null else sent(req, filterParam);
        local rows = if s == null then doc.rows else matching(doc.rows, s.name, s.values, complete);
        listBody(page(rows, req)),
    },

  // One row by the path parameter `param`, found by the document's key: a
  // route-produced 404 if missing.
  one(doc, param='id')::
    if isStored(doc) then {
      // A stored collection is already keyed, so there is no index to build.
      GET(req):
        local id = pathParam(req, param);
        local rec = store.get(doc.stored, id);
        if rec != null then { body: rec }
        else errors.notFound404(id),
    } else {
      local rows = indexOf(doc),

      GET(req):
        local id = pathParam(req, param);
        if id in rows then { body: rows[id] }
        else errors.notFound404(id),
    },

  // A document backed by the data clients write: the collection `name` of the
  // liar file's `store::`, whose records are identified by `key`.
  // `transform(req, body)`, if given, reshapes what a client sent before
  // `create`, `replace` or `patch` stores it.
  stored(name, key='id', transform=null):: { stored: name, key: key, transform: transform },

  // POST: a new record, 201 with the record as stored. The key is the body's own
  // if it has one (409 when that record exists), else the next free integer.
  create(doc):: {
    POST(req):
      local body = incoming(doc, req);
      if !std.isObject(body) then notAnObject
      else
        local given = doc.key in body;
        local minted = store.nextId(doc.stored);
        local id = if given then std.toString(body[doc.key]) else std.toString(minted);
        local rec = if given then body else body { [doc.key]: minted };
        if store.get(doc.stored, id) != null then errors.response(409, 'already exists', { id: id })
        else { status: 201, body: rec, store: { [doc.stored]: { [id]: rec } } },
  },

  // PUT: replaces the record the path parameter `param` names with the body,
  // 404 if there is none. A route that wants PUT to create handwrites it.
  replace(doc, param='id'):: {
    PUT(req): update(doc, req, param, function(existing, body) body),
  },

  // PATCH: merges the body into the record `param` names as an RFC 7396 merge
  // patch (a null removes a field), 404 if there is none.
  patch(doc, param='id'):: {
    PATCH(req): update(doc, req, param, function(existing, body) std.mergePatch(existing, body)),
  },

  // DELETE: removes the record `param` names, 204, or 404 if there is none.
  remove(doc, param='id'):: {
    DELETE(req):
      local id = pathParam(req, param);
      if store.get(doc.stored, id) != null then { status: 204, body: null, store: { [doc.stored]: { [id]: null } } }
      else errors.notFound404(id),
  },

  // The pieces, for a handler that composes its own.
  page:: page,
  filter:: filter,
  sort:: sort,
  sortBy:: sortBy,
  link:: link,
  linkHeader:: linkHeader,
  index:: index,
}
