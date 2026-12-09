// One helper per final HTTP status (200-599; 1xx is never a route's result,
// as the envelope section of the router reference says), so any response liar
// serves can be mocked by name instead of `{ status: N, body: ... }` written
// out in twelve places. Every name ends in its status code and the codes
// therefore sort in reading order: `badRequest400`, `notFound404`,
// `tooManyRequests429`. A bare `notFound` would read as well but sort by
// meaning, and invite naming only the statuses a route happened to need.
//
// This ships inside the binary as `import 'liar/errors.libsonnet'`. To change
// the envelope, copy this file into your project's lib/ and point the one
// import at the copy.
//
// These are route-produced responses, so liar serves them as-is and adds no
// Liar marker: the marker's absence is how you tell your mock's error from
// liar's own (a request that matched no route at all, a method a route does
// not allow, a config error).
//
// A 4xx or 5xx helper answers the one error shape, Problem Details (RFC 9457)
// as application/problem+json: `{type, title, status, detail} + extra` at its
// status, the same members liar's own errors have, so a mock answers every
// error in one shape. The generic constructor is `response` and not `error`
// because error is a Jsonnet keyword. A 2xx or 3xx helper instead takes the
// caller's own `body`: there is no one shape a success has.
//
// To make any of these slow, add the envelope's `delay` field yourself, in
// milliseconds: `errors.serviceUnavailable503() + { delay: 2000 }`.
local problemJson = 'application/problem+json';

// The phrase of each status the IANA HTTP Status Code Registry (RFC 9110's)
// registers from 400 up, which is a Problem's `title`. A status not here, such
// as a 499, has no title, which RFC 9457 allows. internal/server/problem.go
// holds the same phrases for the statuses liar answers itself; a test keeps
// the two in step.
local titles = {
  '400': 'Bad Request',
  '401': 'Unauthorized',
  '402': 'Payment Required',
  '403': 'Forbidden',
  '404': 'Not Found',
  '405': 'Method Not Allowed',
  '406': 'Not Acceptable',
  '407': 'Proxy Authentication Required',
  '408': 'Request Timeout',
  '409': 'Conflict',
  '410': 'Gone',
  '411': 'Length Required',
  '412': 'Precondition Failed',
  '413': 'Content Too Large',
  '414': 'URI Too Long',
  '415': 'Unsupported Media Type',
  '416': 'Range Not Satisfiable',
  '417': 'Expectation Failed',
  '418': "I'm a teapot",
  '421': 'Misdirected Request',
  '422': 'Unprocessable Content',
  '423': 'Locked',
  '424': 'Failed Dependency',
  '425': 'Too Early',
  '426': 'Upgrade Required',
  '428': 'Precondition Required',
  '429': 'Too Many Requests',
  '431': 'Request Header Fields Too Large',
  '451': 'Unavailable For Legal Reasons',
  '500': 'Internal Server Error',
  '501': 'Not Implemented',
  '502': 'Bad Gateway',
  '503': 'Service Unavailable',
  '504': 'Gateway Timeout',
  '505': 'HTTP Version Not Supported',
  '506': 'Variant Also Negotiates',
  '507': 'Insufficient Storage',
  '508': 'Loop Detected',
  '510': 'Not Extended',
  '511': 'Network Authentication Required',
};

{
  // The one error shape: Problem Details at `status`, `message` as its
  // `detail`. What every 4xx and 5xx helper below is built from. `extra` merges
  // last, so a mock may set its own type, title, detail or instance, or add
  // members; only a `status` that differs from the HTTP status is refused,
  // because RFC 9457 says the member is the HTTP status.
  response(status, message, extra={})::
    if std.isObject(extra) && std.objectHas(extra, 'status') && extra.status != status then
      error 'liar/errors.libsonnet: response(%d, ...): extra has status %s, which differs from the HTTP status %d; RFC 9457 says the two are one, so remove status from extra' % [status, std.manifestJsonMinified(extra.status), status]
    else {
      status: status,
      headers: { 'Content-Type': problemJson },
      body: { type: 'about:blank', status: status, detail: message }
            + (local key = std.toString(status); if std.objectHas(titles, key) then { title: titles[key] } else {})
            + extra,
    },

  // Bare status + body (+ optional headers), for a 2xx or 3xx: there is no
  // `error` field to merge extras into, so headers are passed and applied
  // separately instead.
  local envelope(status, body, headers={}) =
    { status: status, body: body } + (if headers == {} then {} else { headers: headers }),

  // A response with headers added to the ones it has, its Content-Type among them.
  local withHeaders(resp, headers) = resp { headers: resp.headers + headers },

  local retryAfterHeader(retryAfter) =
    if retryAfter == null then {} else { 'Retry-After': std.toString(retryAfter) },

  local locationOf(location) = if location == null then {} else { Location: location },

  // A helper for a 4xx/5xx that is nothing but `response(code, message, extra)`:
  // one function per status without repeating the same two-line body 40 times.
  local err(code, defaultMessage) =
    function(message=defaultMessage, extra={}) self.response(code, message, extra),

  // ---- 2xx ----

  ok200(body):: envelope(200, body),
  created201(body, location=null):: envelope(201, body, locationOf(location)),
  accepted202(body=null):: envelope(202, body),
  nonAuthoritativeInformation203(body):: envelope(203, body),
  noContent204():: envelope(204, null),
  resetContent205():: envelope(205, null),
  partialContent206(body):: envelope(206, body),
  multiStatus207(body):: envelope(207, body),
  alreadyReported208(body):: envelope(208, body),
  imUsed226(body):: envelope(226, body),

  // ---- 3xx ----

  multipleChoices300(body, location=null):: envelope(300, body, locationOf(location)),
  movedPermanently301(location, body=null):: envelope(301, body, { Location: location }),
  found302(location, body=null):: envelope(302, body, { Location: location }),
  seeOther303(location, body=null):: envelope(303, body, { Location: location }),
  notModified304():: envelope(304, null),
  useProxy305(location, body=null):: envelope(305, body, { Location: location }),
  temporaryRedirect307(location, body=null):: envelope(307, body, { Location: location }),
  permanentRedirect308(location, body=null):: envelope(308, body, { Location: location }),

  // ---- 4xx ----

  badRequest400(message, extra={}):: self.response(400, message, extra),

  unauthorized401(message='authentication required', extra={}):: self.response(401, message, extra),

  paymentRequired402:: err(402, 'payment required'),

  forbidden403(message='not permitted', extra={}):: self.response(403, message, extra),

  // A missing row: a 404 Problem with detail 'not found' and the id, what api.one
  // and the other combinators answer too, so every miss in a mock reads the same.
  // A route that wants a noun in the detail writes response(404, 'task not found', { id: id }).
  // extra is checked because a string there would be added to the body as text.
  notFound404(id, extra={})::
    if !std.isObject(extra) then
      error 'liar/errors.libsonnet: notFound404(id, extra={}): extra must be an object of fields to add, got %s; notFound404 takes the id alone, notFound404(id), and answers "not found"' % std.type(extra)
    else self.response(404, 'not found', { id: id } + extra),

  // `allow`, if set, is the array of methods the route does accept; it
  // becomes the `Allow` header net/http would otherwise have to add itself.
  methodNotAllowed405(message='method not allowed', extra={}, allow=null)::
    withHeaders(self.response(405, message, extra), if allow == null then {} else { Allow: std.join(', ', allow) }),

  notAcceptable406:: err(406, 'not acceptable'),
  proxyAuthenticationRequired407:: err(407, 'proxy authentication required'),
  requestTimeout408:: err(408, 'request timeout'),
  conflict409:: err(409, 'conflict'),
  gone410:: err(410, 'gone'),
  lengthRequired411:: err(411, 'length required'),
  preconditionFailed412:: err(412, 'precondition failed'),
  contentTooLarge413:: err(413, 'content too large'),
  uriTooLong414:: err(414, 'uri too long'),
  unsupportedMediaType415:: err(415, 'unsupported media type'),
  rangeNotSatisfiable416:: err(416, 'range not satisfiable'),
  expectationFailed417:: err(417, 'expectation failed'),
  imATeapot418:: err(418, "i'm a teapot"),
  misdirectedRequest421:: err(421, 'misdirected request'),
  unprocessableContent422:: err(422, 'unprocessable content'),
  locked423:: err(423, 'locked'),
  failedDependency424:: err(424, 'failed dependency'),
  tooEarly425:: err(425, 'too early'),
  upgradeRequired426:: err(426, 'upgrade required'),
  preconditionRequired428:: err(428, 'precondition required'),

  // `retryAfter`, if set, is a number of seconds or an HTTP-date string; it
  // becomes the `Retry-After` header, unquoted.
  tooManyRequests429(message='too many requests', extra={}, retryAfter=null)::
    withHeaders(self.response(429, message, extra), retryAfterHeader(retryAfter)),

  requestHeaderFieldsTooLarge431:: err(431, 'request header fields too large'),
  unavailableForLegalReasons451:: err(451, 'unavailable for legal reasons'),

  // ---- 5xx ----

  internalServerError500:: err(500, 'internal server error'),
  notImplemented501:: err(501, 'not implemented'),
  badGateway502:: err(502, 'bad gateway'),

  // `retryAfter` as in tooManyRequests429.
  serviceUnavailable503(message='service unavailable', extra={}, retryAfter=null)::
    withHeaders(self.response(503, message, extra), retryAfterHeader(retryAfter)),

  gatewayTimeout504:: err(504, 'gateway timeout'),
  httpVersionNotSupported505:: err(505, 'http version not supported'),
  variantAlsoNegotiates506:: err(506, 'variant also negotiates'),
  insufficientStorage507:: err(507, 'insufficient storage'),
  loopDetected508:: err(508, 'loop detected'),
  notExtended510:: err(510, 'not extended'),
  networkAuthenticationRequired511:: err(511, 'network authentication required'),
}
