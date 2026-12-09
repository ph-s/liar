// The jobs operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Job = import '../model/Job.libsonnet';
local http = import 'liar/http.libsonnet';
local url = import 'liar/url.libsonnet';

{
  '/jobs/{jobId}/run': {
    // runJob
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '202': { status: 202, body: Job.new({
          id: 'job-1',
          state: 'running',
        }) },
      };
      // What the spec's callbacks send after a success, each to the URL its runtime expression
      // names in the request or the response; one whose URL names nothing is not sent.
      local callbacks(res) =
        local named = std.mapWithKey(function(k, v) if std.isNumber(v) then std.toString(v) else if std.isString(v) then v else null, {
          '$request.header.X-Audit': std.get(req.headers, 'X-Audit'),
          '$request.query.notify': std.get(req.query, 'notify'),
        });
        [c for c in [
          // audit
          if named['$request.header.X-Audit'] != null then { url: named['$request.header.X-Audit'] + '/audit/' + req.method, method: 'NOTIFY', headers: { 'Content-Type': 'text/plain' }, body: 'job started' },
          // echo
          if named['$request.query.notify'] != null then { url: named['$request.query.notify'] + '/echo?of=' + req.scheme + '://' + req.authority + req.target, method: 'POST' },
          // progress
          if named['$request.query.notify'] != null then { url: named['$request.query.notify'] + '/jobs/' + req.path.jobId, method: 'POST', headers: { 'X-Attempt': '1', 'X-Signature': 't=1,v1=abc' }, body: Job.new({
            id: 'job-1',
            percent: 50,
            state: 'running',
          }) },
          // progress
          if named['$request.query.notify'] != null then { url: named['$request.query.notify'] + '/jobs/' + req.path.jobId, method: 'QUERY', body: {
            since: 0,
          } },
        ] if c != null && url.isHttp(c.url)];
      local response = responses['202'] { send: callbacks(responses['202']) };
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
