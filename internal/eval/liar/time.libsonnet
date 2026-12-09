// Instants and the mock's clock. An instant is an RFC 3339 string in UTC, such as
// '2025-01-01T00:00:00Z', and every member that answers one answers that form. A duration is
// Go's syntax, '1h30m', '90s' or '-24h', or a number of seconds.
//
//   local time = import 'liar/time.libsonnet';
//   { '/session': { POST(req): { createdAt: time.now(), expiresAt: time.add(time.now(), '1h') } } }
//
// `now()` reads the mock's clock, which is frozen: at 2025-04-01T12:34:56Z unless `--clock`
// names another instant, `start` (the moment liar started) or `real` (the machine's clock, which
// gives up the same answer to the same requests). Under `real`, call it inside a handler: a value
// at the top of a file is computed once per evaluator and kept.
//
// This ships inside the binary as `import 'liar/time.libsonnet'` and is optional, like the other
// libraries.
{
  // The mock's clock.
  now():: std.native('time.now')(),

  // s read as an instant: RFC 3339 at any offset by default, 'http' for an HTTP date
  // (Wed, 01 Jan 2025 00:00:00 GMT), or a Go layout such as '2006-01-02'.
  parse(s, layout=null):: std.native('time.parse')(s, layout),

  // t written in a layout parse takes, in UTC.
  format(t, layout=null):: std.native('time.format')(t, layout),

  // t moved by duration, which may be negative.
  add(t, duration):: std.native('time.add')(t, duration),

  // a - b in seconds, negative when a is the earlier.
  diff(a, b):: std.native('time.diff')(a, b),

  epoch:: '1970-01-01T00:00:00Z',

  // Seconds since the epoch, the form a JWT's exp, nbf and iat take.
  unix(t):: self.diff(t, self.epoch),

  // The instant `seconds` after the epoch.
  fromUnix(seconds):: self.add(self.epoch, seconds),
}
