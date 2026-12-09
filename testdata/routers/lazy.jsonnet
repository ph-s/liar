// MUST NOT be forced by route table extraction: both values raise if forced
// or called. This is the fixture that proves std.objectFields never forces
// route values: extraction must list methods for /boom without raising.
{
  '/boom': { GET(req): error 'boom', POST: 1 / 0 },
}
