// MUST be rejected at evaluation, not load: router['/weird'] is a valid
// object (method map), but the GET method's own value is neither a function
// nor an object. Forcing this at load would break RouteTable's laziness
// guarantee, so eval.EvaluateRoute is what rejects it.
{
  '/weird': { GET: 'this is not a valid route value' },
}
