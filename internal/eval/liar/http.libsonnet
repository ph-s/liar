// Answering a request as an operation declares it: the responses it can give, the parameters
// and the body it takes. A route builds the response it means to give, and http.answer gives it
// unless the request asks for another declared status or breaks what the operation takes.
//
//   local http = import 'liar/http.libsonnet';
//   local responses = { '200': { status: 200, body: pet }, '404': http.empty(404) };
//   {
//     '/pets/{id}': {
//       GET(req): http.answer(req, {
//         responses: responses,
//         params: [{ name: 'id', 'in': 'path', type: 'integer', schema: { type: 'integer', minimum: 1 }, invalid: '404' }],
//       }, if pet == null then responses['404'] else responses['200']),
//     },
//   }
//
// This ships inside the binary as `import 'liar/http.libsonnet'` and is optional, like the
// other libraries.

local errors = import 'liar/errors.libsonnet';
local schema = import 'liar/schema.libsonnet';

// A response with no body: text/plain, so '' is sent as no bytes at all.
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

// A declared status, or the default response at any other; a status the operation cannot
// answer is the caller's mistake, and says which it can.
local declared(responses, code) =
  if code in responses then responses[code]
  else if 'default' in responses && isStatus(code) then responses.default { status: std.parseInt(code) }
  else errors.response(
    400,
    'Prefer: code=%s is not a status this operation declares' % code,
    { declared: std.objectFields(responses) }
  );

// The response that refuses a request one part of which breaks its schema: the declared
// status invalid names, else the default response at that status, as Prefer: code= gives it,
// else no body; or with showViolations the violations as Problem Details.
local refuse(op, invalid, what, violations) =
  local responses = std.get(op, 'responses', {});
  local response =
    if invalid in responses then responses[invalid]
    else if 'default' in responses then responses.default { status: std.parseInt(invalid) }
    else empty(std.parseInt(invalid));
  std.trace(
    'the request %s: %s' % [what[0], std.join('; ', violations)],
    if std.get(op, 'showViolations', false) then errors.response(response.status, 'the request %s' % what[1], { violations: violations })
    else response
  );

// Whether a request sends a JSON Patch, not a merge patch.
local isJsonPatch(req) = std.length(std.findSubstr('json-patch', std.asciiLower(std.get(req.headers, 'Content-Type', '')))) > 0;

// ok, unless the request body breaks op.requestBody.schema.
local bodyChecked(req, op, ok) =
  local body = op.requestBody;
  if req.body == null && !std.get(body, 'required', false) then ok
  else if std.isString(req.body) && std.get(body, 'nonJson', false) then ok
  else if std.get(body, 'jsonPatch', false) && isJsonPatch(req) then ok
  else
    local violations = schema.validate(body.schema, req.body);
    if violations == [] then ok
    else refuse(op, std.get(body, 'invalid', '400'), ['body breaks its schema', 'body does not match its schema'], violations);

local digits(s) = s != '' && std.all([std.member('0123456789', c) for c in std.stringChars(s)]);
local unsigned(s) = if std.startsWith(s, '-') then s[1:] else s;
local isInteger(s) = digits(unsigned(s));

// A JSON number, which std.parseJson reads: no leading zero, a fraction and an exponent each
// with digits.
local isNumber(s) =
  local parts = std.splitLimit(std.asciiLower(unsigned(s)), 'e', 1);
  local mantissa = std.splitLimit(parts[0], '.', 1);
  local exponent = if std.length(parts) == 1 then '0' else std.lstripChars(parts[1], '+-');
  digits(mantissa[0]) && (mantissa[0] == '0' || !std.startsWith(mantissa[0], '0'))
  && (std.length(mantissa) == 1 || digits(mantissa[1])) && digits(exponent);

// A parameter's string as its type reads it, or the string itself where it reads as nothing of
// that type, which the schema then refuses as the wrong type.
local read(s, type) =
  if type == 'integer' && isInteger(s) then std.parseInt(s)
  else if type == 'number' && isInteger(s) then std.parseInt(s)
  else if type == 'number' && isNumber(s) then std.parseJson(s)
  else if type == 'boolean' && (s == 'true' || s == 'false') then s == 'true'
  else s;

// The query string, every value of each key, as an object: each field read as fields says, an
// array's from every value of its key, any other from its first.
local formFields(queryAll, fields) = {
  [k]:
    local f = std.get(fields, k, 'string');
    if std.isObject(f) then [read(v, f.items) for v in queryAll[k]] else read(queryAll[k][0], f)
  for k in std.objectFields(queryAll)
};

// What is wrong with the parameter p of req, each with the status that answers it.
local paramProblems(req, p) =
  local where = '%s parameter %s' % [p['in'], p.name];
  local sent =
    if p['in'] == 'path' then std.get(req.path, p.name)
    else if p['in'] == 'header' then std.get(req.headers, p.name)
    else if p['in'] == 'querystring' then if req.queryAll == {} then null else req.queryAll
    else if std.get(p, 'explode', false) then std.get(req.queryAll, p.name)
    else std.get(req.query, p.name);
  local invalid = std.get(p, 'invalid', '400');
  if sent == null then
    if std.get(p, 'required', false) then [{ invalid: invalid, message: where + ' is required' }] else []
  else
    local value =
      if p['in'] == 'querystring' then formFields(sent, std.get(p, 'fields', {}))
      else if 'items' in p then [read(v, p.items) for v in (if std.isArray(sent) then sent else std.split(sent, std.get(p, 'delimiter', ',')))]
      else read(sent, std.get(p, 'type', 'string'));
    [{ invalid: invalid, message: where + v[1:] } for v in schema.validate(std.get(p, 'schema', {}), value)];

// ok, unless a parameter of the request is missing or breaks op.params. The first one wrong
// says which status answers.
local paramsChecked(req, op, ok) =
  local problems = std.flattenArrays([paramProblems(req, p) for p in op.params]);
  if problems == [] then ok
  else refuse(op, problems[0].invalid, ['parameters break their schemas', 'parameters do not match their schemas'], [p.message for p in problems]);

{
  // response, unless the request asks for another declared status with `Prefer: code=NNN`, or
  // breaks what op takes: then op's own response for that, and response is never read, so a
  // write or a send it carries is not made. op is { responses, params, requestBody,
  // showViolations }, each optional:
  //   responses       every status the operation can answer, by code, and default for any
  //                   other: what Prefer and a refusal answer with
  //   params          each parameter checked: name; in (path, query, header, or querystring for
  //                   the whole query string as an object); required; type, what its string is
  //                   read as (integer, number, boolean, string), or items for a list, sent as
  //                   repeated keys (explode) or split at delimiter (',' by default); for a
  //                   querystring, fields, what each field is read as; schema, the JSON Schema
  //                   the value holds to; invalid, the status that answers one that does not
  //   requestBody     schema; invalid; required; nonJson, a body that is not JSON accepted
  //                   unchecked; jsonPatch, a JSON Patch accepted unchecked, since applying it
  //                   checks it
  //   showViolations  true answers a request that breaks a schema with the violations, as
  //                   Problem Details, in place of the declared response
  // invalid is '400' where it is not given, and a status responses does not declare is answered
  // from default at that status, else with no body. Parameters are checked first, then the body; the violations go to std.trace.
  answer(req, op, response)::
    local code = preferred(req);
    if code != null then declared(std.get(op, 'responses', {}), code)
    else
      local bodyOk = if 'requestBody' in op then bodyChecked(req, op, response) else response;
      if 'params' in op then paramsChecked(req, op, bodyOk) else bodyOk,

  // A response with no body, status and headers as given; Content-Type is text/plain, so no
  // bytes are sent.
  empty:: empty,

  // Raises message, as error does, and marks the request rejected: the client sent what the
  // route does not accept. liar answers 500, with the marker rejected in place of config-error,
  // and the error's text as the body. Written where a check fails:
  // assert cond : http.reject('what is wrong');
  reject(message):: std.native('http.reject')(message),
}
