// The error body this API's operations share, the spec's components/schemas/Error. The
// routes answer their errors with at(status, message), message the spec's description of
// that response, so a change here changes every one of them.
//
// own(e) is the router's onError::, the same body for the errors liar answers itself: a body
// that is not JSON (400), a path or a method the spec does not declare (404, 405), a body over
// 1 MiB (413). e.message is liar's own text; e.marker, e.method and e.path say what it was
// about. liar keeps the status and marks the response Liar.
local Error = import '../model/Error.libsonnet';

{
  at(status, message):: { status: status, body: Error.new({ message: message }) },
  own(e):: { body: Error.new({ message: e.message }) },
}
