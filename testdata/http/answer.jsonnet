// Each field hands liar/http.libsonnet a request, an operation and the response the route
// means to give, and is what http.answer gives. violations is the same, with showViolations.
local http = import 'liar/http.libsonnet';

local req(headers={}, body=null, query={}, queryAll={}, path={}) = {
  method: 'POST',
  target: '/things',
  scheme: 'http',
  authority: 'localhost:8080',
  headers: headers,
  body: body,
  query: query,
  queryAll: queryAll,
  path: path,
};

local ok = { status: 200, body: 'ok' };
local cases(shown) =
  local op = { responses: { '200': ok, '404': { status: 404, body: 'missing' } }, showViolations: shown };
  local withDefault = op { responses+: { default: { status: 500, body: 'other' } } };
  local withBody = op { requestBody: { schema: { type: 'object', required: ['name'] }, invalid: '422' } };
  local declaredInvalid = withBody { responses+: { '422': { status: 422, body: 'declared' } } };
  local withParams = declaredInvalid {
    responses+: { '400': { status: 400, body: 'bad parameter' } },
    params: [
      { name: 'id', 'in': 'path', type: 'integer', schema: { type: 'integer', minimum: 1 }, invalid: '404' },
      { name: 'limit', 'in': 'query', type: 'number', schema: { type: 'number' }, invalid: '400' },
      { name: 'tags', 'in': 'query', items: 'boolean', explode: true, schema: { type: 'array', items: { type: 'boolean' } }, invalid: '400' },
      { name: 'ids', 'in': 'query', items: 'integer', delimiter: '|', schema: { type: 'array', items: { type: 'integer' } }, invalid: '400' },
      { name: 'X-Tenant', 'in': 'header', required: true, schema: { type: 'string', pattern: '^t' }, invalid: '400' },
    ],
  };
  local queryString = op { params: [{ name: 'q', 'in': 'querystring', fields: { n: 'integer', all: { items: 'boolean' } }, schema: { type: 'object', properties: { n: { type: 'integer' }, all: { type: 'array', items: { type: 'boolean' } } } } }] };
  local tenant = { 'X-Tenant': 't1' };
  local writes = ok { store: { things: { '1': { id: 1 } } }, send: [{ url: 'http://localhost:9/h', method: 'POST' }] };
  {
    theResponse: http.answer(req(), op, ok),
    anyResponse: http.answer(req(), op, { status: 201, body: 'made' }),
    noOp: http.answer(req(), {}, ok),
    preferDeclared: http.answer(req({ Prefer: 'code=404' }), op, ok),
    preferAmongOthers: http.answer(req({ Prefer: 'respond-async, code=404' }), op, ok),
    preferUndeclared: http.answer(req({ Prefer: 'code=418' }), op, ok),
    preferUndeclaredWithDefault: http.answer(req({ Prefer: 'code=418' }), withDefault, ok),
    preferNotAStatusWithDefault: http.answer(req({ Prefer: 'code=1000' }), withDefault, ok),
    preferNeverReadsTheResponse: http.answer(req({ Prefer: 'code=404' }), op, error 'read'),
    jsonPatchUnchecked: http.answer(req({ 'Content-Type': 'application/json-patch+json' }, body=[{ op: 'remove', path: '/a' }]), withBody { requestBody+: { jsonPatch: true } }, ok),
    mergePatchChecked: http.answer(req({ 'Content-Type': 'application/merge-patch+json' }, body={}), withBody { requestBody+: { jsonPatch: true } }, ok),
    noBodyNotRequired: http.answer(req(), withBody, ok),
    noBodyRequired: http.answer(req(), withBody { requestBody+: { required: true } }, ok),
    bodyFits: http.answer(req(body={ name: 'x' }), withBody, ok),
    bodyBreaksUndeclared: http.answer(req(body={}), withBody, ok),
    bodyBreaksDeclared: http.answer(req(body={}), declaredInvalid, ok),
    bodyBreaksWithNoInvalid: http.answer(req(body={}), op { requestBody: { schema: { type: 'object', required: ['name'] } } }, ok),
    textAcceptedUnchecked: http.answer(req(body='plain'), withBody { requestBody+: { nonJson: true } }, ok),
    textChecked: http.answer(req(body='plain'), declaredInvalid, ok),
    paramsFit: http.answer(req(tenant, body={ name: 'x' }, path={ id: '3' }, query={ limit: '1.5e2', tags: 'true', ids: '1|2' }, queryAll={ tags: ['true', 'false'], ids: ['1|2'] }), withParams, ok),
    paramRequiredMissing: http.answer(req(body={ name: 'x' }, path={ id: '3' }), withParams, ok),
    paramOfTheWrongType: http.answer(req(tenant, path={ id: '3' }, query={ limit: 'ten' }), withParams, ok),
    pathParamBreaksItsSchema: http.answer(req(tenant, path={ id: '0' }), withParams, ok),
    paramArrayItemBreaksItsType: http.answer(req(tenant, path={ id: '3' }, query={ tags: 'yes' }, queryAll={ tags: ['true', 'yes'] }), withParams, ok),
    paramSplitAtItsDelimiter: http.answer(req(tenant, path={ id: '3' }, query={ ids: '1|x' }, queryAll={ ids: ['1|x'] }), withParams, ok),
    paramsBeforeTheBody: http.answer(req(path={ id: '3' }, body={}), withParams, ok),
    queryStringFits: http.answer(req(query={ n: '2', all: 'true' }, queryAll={ n: ['2'], all: ['true', 'false'] }), queryString, ok),
    queryStringBreaks: http.answer(req(query={ n: 'x' }, queryAll={ n: ['x'] }), queryString, ok),
    aWriteAndASendGoWithTheResponse: http.answer(req(), op, writes),
    noWriteOrSendOnAPreferredStatus: http.answer(req({ Prefer: 'code=200' }), op, writes),
    noWriteOrSendOnARefusal: http.answer(req(body={}), withBody, writes),
    empty: http.empty(204),
    emptyWithHeaders: http.empty(200, { 'X-Rate-Limit': '5' }),
  };

{ declared: cases(false), violations: cases(true) }
