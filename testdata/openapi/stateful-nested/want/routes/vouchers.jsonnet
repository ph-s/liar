// The vouchers operations.
//
// Each builds the response it answers with, and declares what the spec does: every status
// it can answer (responses), its parameters and its request body. http.answer gives the
// declared response a client asks for with Prefer: code=NNN, or the one for a parameter or
// a body that breaks its schema, in place of the operation's own.

local Voucher = import '../model/Voucher.libsonnet';
local api = import 'liar/api.libsonnet';
local http = import 'liar/http.libsonnet';
local url = import 'liar/url.libsonnet';

local rand = import 'liar/rand.libsonnet';

// The request body schemas, each with the schemas it refers to.
local schemas = {
  issueVoucherBody: import '../schema/issueVoucherBody.json',
};

// The records in ../data/, each through its model, so a record names only the fields
// that matter and new() gives it the rest.
local records = {
  // TODO(liar): add the records a test needs to data/Voucher.json.
  Voucher: [Voucher.new(r) for r in import '../data/Voucher.json'],
};

{
  '/vouchers': {
    // listVouchers
    GET(req):
      local responses = {
        '200': { status: 200, body: records.Voucher },
      };
      local response = responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
    // issueVoucher
    // TODO(liar): if a later request reads what this request changes, keep the change in the store here.
    POST(req):
      local responses = {
        '201': { status: 201, headers: { Location: std.rstripChars(std.split(req.target, '?')[0], '/') + '/' + url.encode(std.toString('00000000-0000-4000-8000-%012d' % rand.between(rand.derive(0, 1), 0, 999999))) }, body: Voucher.new() },
      };
      local response = responses['201'];
      http.answer(req, {
        responses: responses,
        requestBody: { schema: schemas.issueVoucherBody, invalid: '400' },
      }, response),
  },
  '/vouchers/{code}': {
    // getVoucher
    GET(req):
      local found = std.get(api.index(records.Voucher, 'code'), req.path.code);
      local responses = {
        '200': { status: 200, body: found },
        '404': http.empty(404),
      };
      local response = if found == null then responses['404'] else responses['200'];
      http.answer(req, {
        responses: responses,
      }, response),
  },
}
