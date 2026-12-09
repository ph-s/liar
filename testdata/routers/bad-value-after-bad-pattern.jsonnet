// Two routes wrong in different ways: the first in field order has a pattern
// router.Load refuses, the second a value that is not a method map. The load
// reports the first, whichever check finds it.
{
  '/a/{rest...}/b': { GET: { body: null } },
  '/b': 'this is not a method map',
}
