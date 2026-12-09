// The gauges operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Gauge = import '../model/Gauge.libsonnet';
local http = import 'liar/http.libsonnet';
local store = import 'liar/store.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  NewGauge: import '../schema/NewGauge.json',
};

{
  '/gauges': {
    // listGauges
    GET(req):
      local responses = {
        '200': { status: 200, body: [Gauge.new(r) for r in store.rows('Gauge')] },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
  '/gauges/{gaugeId}': {
    // getGauge
    GET(req):
      local stored = store.get('Gauge', req.path.gaugeId);
      local found = if stored == null then null else Gauge.new(stored);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // putGauge
    PUT(req):
      // compute and refuse run only on a body NewGauge accepts; one that breaks it is answered '400' first.
      // Set computed fields in compute. To turn the request down, return a declared status from refuse.
      local compute(rec) = rec;
      local refuse(rec) = null;
      local found = store.get('Gauge', req.path.gaugeId);
      local fields = if std.isObject(req.body) then req.body else {};
      local proposed = if found == null then if found == null then fields { id: std.parseJson(req.path.gaugeId) } else fields else if found == null then fields { id: std.parseJson(req.path.gaugeId) } else fields + { [k]: found[k] for k in ['id'] if k in found };
      local refused = refuse(proposed);
      local rec = compute(proposed);
      local responses = {
        '200': { status: 200, body: Gauge.new(rec) },
        '201': { status: 201, headers: { Location: std.split(req.target, '?')[0] }, body: Gauge.new(rec) },
      };
      local response = if refused != null then responses[refused] else if found == null then responses['201'] { store: { Gauge: { [req.path.gaugeId]: rec } } } else responses['200'] { store: { Gauge: { [req.path.gaugeId]: rec } } };
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.NewGauge, invalid: '400', required: true },
      }, response),
  },
}
