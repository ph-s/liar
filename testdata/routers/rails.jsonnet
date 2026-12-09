// Fixtures for the safety rails, reused by both internal/eval and
// internal/server tests. None of these routes is a pattern to copy; each
// exists to prove one rail.
{
  // Cheap. A test uses this to prove the blast radius of a leaked evaluation
  // is one VM, not the whole server.
  '/fast': {
    GET: { body: { ok: true } },
  },

  // Deliberately expensive and deliberately FINITE.
  //
  // It is a function, not a static value: go-jsonnet memoizes an object's
  // field values for the VM's lifetime, so a static slow route would be slow
  // exactly once and every later request would return instantly from the
  // cache, so nothing to time out.
  //
  // It is not written as recursion. go-jsonnet caps the Jsonnet call stack at
  // 500 frames, so runaway recursion aborts with its own error in
  // milliseconds and never reaches a timeout at all (see '/runaway').
  // std.foldl is a Go builtin and consumes no Jsonnet stack, so this loop is
  // bounded only by time: ~0.35 s on a developer machine, long enough that a
  // millisecond-scale request timeout always fires first, short enough that a
  // test can also let it run to completion without a timeout to see the two
  // paths agree (the interrupt actually stops it now; see '/forever' for
  // the fixture that proves that rather than merely racing it).
  '/slow': {
    GET(req): {
      body: {
        sum: std.foldl(
          function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 1000), 0),
          std.range(1, 400),
          0,
        ),
      },
    },
  },

  // The same shape as '/slow', scaled up a further 250x so it would run for
  // minutes if the interrupt never fired. go-jsonnet has no literal
  // infinite loop that is not runaway recursion (which '/runaway' hits the
  // 500-frame cap on instead), so this is "forever" for a test's purposes: a
  // test that gets its 504 back in milliseconds has proven the interrupt
  // actually stopped the evaluation, not that it happened to race a fast
  // finish: if it did not fire, the request would simply hang.
  '/forever': {
    GET(req): {
      body: {
        sum: std.foldl(
          function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
          std.range(1, 100000),
          0,
        ),
      },
    },
  },

  // Same shape as '/slow', but forces a std.trace call before the expensive
  // loop, so a test can check the trace written up to the moment the
  // interrupt stopped the evaluation is still captured. The trace is
  // the left operand of '+', which go-jsonnet forces before the right one, so
  // it always fires before the loop that gets interrupted.
  '/slow-trace': {
    GET(req):
      local traced = std.trace('started /slow-trace', 0);
      {
        body: {
          sum: traced + std.foldl(
            function(acc, i) acc + std.foldl(function(a, j) a + j, std.range(1, 100000), 0),
            std.range(1, 100000),
            0,
          ),
        },
      },
  },

  // Runaway recursion: a verbatim 500 in milliseconds, never a 504, because
  // the default 500-frame cap stops it first.
  '/runaway': {
    GET(req):
      local loop(n) = if n <= 0 then 0 else n + loop(n - 1);
      { body: { n: loop(1000000) } },
  },

  // Deeper than the default 500-frame cap, shallower than a MaxStack of 2000:
  // fails by default, succeeds when eval.Options raises the cap.
  '/deep': {
    GET(req):
      local loop(n) = if n <= 0 then 0 else n + loop(n - 1);
      { body: { n: loop(1000) } },
  },
}
