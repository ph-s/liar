// The requests the spec's webhooks describe: what the API sends on events of its own.
// The spec gives them no URL and says in no field which request fires them, so each
// is a function of the URL, for the route that should fire it to send:
//
//   local webhooks = import '../lib/webhooks.libsonnet';
//   ... send: [webhooks.jobFinished('http://localhost:3000/hooks')]
//
// A listener beyond loopback needs liar serve --send-to.

local Job = import '../model/Job.libsonnet';

{
  // A job finished
  // TODO(liar): in the route that fires this, add send: [webhooks.jobFinished(url)].
  jobFinished(url):: { url: url, method: 'POST', headers: { 'X-Signature': 't=1,v1=abc' }, body: Job.new({
    id: 'job-1',
    state: 'done',
  }) },
}
