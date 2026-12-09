// How every operation of this mock answers. liar import wrote it; it is yours to edit.
//
// A route hands answer() its operation as the spec declares it:
//   default    the status it answers with
//   responses  every status the spec declares, each a response
//   body       when the spec gives the request body a JSON schema: the schema; the declared
//              status that answers a body breaking it (invalid); whether a body is
//              required; whether a body that is not JSON is accepted unchecked (nonJson); and
//              whether one sent as application/json-patch+json is, since applying it is what
//              checks it (jsonPatch)
//
// A client asks for another declared status with `Prefer: code=404`. A parameter that is
// missing or breaks its schema, and then a body that breaks its own, is answered with the
// spec's own invalid response, and the violations go to std.trace, which `liar serve -v` and
// the MCP log tool show.
//
// liar import writes only what this mock's routes call; liar docs router describes the
// built-in libraries a route can call as well.

local errors = import 'liar/errors.libsonnet';

// Set this to true and a request that breaks its schema is answered with the violations, as
// Problem Details with a violations member, instead of with the spec's response. Left false,
// the client sees what the spec declares, and the violations are in the log either way.
local showViolations = false;

// A response with no body; headers are the ones the spec declares for it.
local empty(status, headers={}) = { status: status, headers: { 'Content-Type': 'text/plain; charset=utf-8' } + headers, body: '' };

// The status a Prefer: code=NNN header asks for, or null. Prefer can carry several
// preferences separated by commas; only code is read.
local preferred(req) =
  local prefs = [std.stripChars(p, ' \t') for p in std.split(std.get(req.headers, 'Prefer', ''), ',')];
  local codes = [p[std.length('code='):] for p in prefs if std.startsWith(p, 'code=')];
  if codes == [] then null else codes[0];

local isStatus(code) =
  std.length(code) == 3
  && std.all([std.member('0123456789', c) for c in std.stringChars(code)])
  && std.parseInt(code) >= 200 && std.parseInt(code) <= 599;

// A declared status, or the spec's default response at any other; a status the operation
// cannot answer is the caller's mistake, and says which it can.
local pick(op, code) =
  if code in op.responses then op.responses[code]
  else if 'default' in op.responses && isStatus(code) then op.responses.default { status: std.parseInt(code) }
  else errors.response(
    400,
    'Prefer: code=%s is not a status this operation declares' % code,
    { declared: std.objectFields(op.responses) }
  );

// The response that refuses a request one part of which breaks its schema: the declared
// status invalid names, or with showViolations the violations as Problem Details.
local refuse(op, invalid, what, violations) =
  local declared =
    if invalid in op.responses then op.responses[invalid]
    else empty(std.parseInt(invalid));
  std.trace(
    'the request %s: %s' % [what[0], std.join('; ', violations)],
    if showViolations then errors.response(declared.status, 'the request %s' % what[1], { violations: violations })
    else declared
  );

// ok, unless the request body breaks op.body.schema.
local bodyChecked(req, op, ok) =
  local body = op.body;
  if req.body == null && !std.get(body, 'required', false) then ok
  else if std.isString(req.body) && std.get(body, 'nonJson', false) then ok
  else
    local violations = std.native('validate')(body.schema, req.body);
    if violations == [] then ok
    else refuse(op, body.invalid, ['body breaks its schema', 'body does not match its schema'], violations);

{

  // The response op gives req.
  answer(req, op)::
    local code = preferred(req);
    if code != null then pick(op, code)
    else
      // A lookup that finds no record answers 404: the declared one, else the spec's default
      // response with that status, else a bare one.
      local declared =
        if op.default in op.responses then op.responses[op.default]
        else if 'default' in op.responses && isStatus(op.default) then op.responses.default { status: std.parseInt(op.default) }
        else empty(std.parseInt(op.default));
      // A write is made only when the request is answered as it asked: not on a refusal,
      // not on a 404 for a record that is not there, and not on a status Prefer picked.
      local ok = if 'store' in op && declared.status < 300 then declared { store: op.store } else declared;
      local bodyOk = if 'body' in op then bodyChecked(req, op, ok) else ok;
      bodyOk,

  // The request body as fields to merge into a record: {} when it is not an object. ignored
  // are fields the client does not set, the readOnly ones, which are left out. at is where
  // the record is inside the body, when the spec wraps it: ['data'] for { data: {...} }.
  // unset are fields the record cannot hold null in, which a null sent for leaves out.
  fields(req, ignored=[], at=[], unset=[])::
    local body = std.foldl(function(v, k) if std.isObject(v) then std.get(v, k) else null, at, req.body);
    if !std.isObject(body) then {}
    else std.foldl(std.objectRemoveKey, ignored + [f for f in unset if f in body && body[f] == null], body),

  // fields with what the record found holds of keep: its key, the fields the server sets and
  // the parents it sits under, so a write cannot move a record or rewrite them. Where nothing
  // was found they stay as they are: the write is not made, and a response Prefer asks for
  // still has something to show.
  kept(fields, found, keep)::
    if found == null || !std.isObject(fields) then fields
    else fields + { [k]: found[k] for k in keep if k in found },

  // Where a record is: the request's own path, or below it when key is given, as a Location
  // header says it.
  location(req, key=null)::
    local path = std.split(req.target, '?')[0];
    if key == null then path
    else (if std.endsWith(path, '/') then path else path + '/') + std.native('url.encode')(std.toString(key)),

  // A response with no body, for a status the spec declares no content for.
  empty:: empty,
}
