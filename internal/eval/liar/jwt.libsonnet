// JSON Web Tokens: issue the bearer token a client logs in for, and check the one it sends.
//
//   local jwt = import 'liar/jwt.libsonnet';
//   local bearer(req) = std.strReplace(std.get(req.headers, 'Authorization', ''), 'Bearer ', '');
//   { '/me': { GET(req):
//       local v = jwt.verify(bearer(req), 'secret', ['HS256']);
//       if v.ok then { sub: v.claims.sub } else { status: 401, body: { 'error': v.reason } } } }
//
// alg is one of HS256, HS384, HS512 (key: the shared secret), RS256, RS384, RS512, ES256, ES384,
// ES512 or EdDSA (key: a PEM key). Every signature is deterministic, so a route that signs answers
// the same bytes to the same request.
//
// decode and verify answer { ok: true, header, claims } or { ok: false, reason }, never an
// error: Jsonnet cannot catch one, and a bad token is a 401 the mock answers, not a 500.
//
// This ships inside the binary as `import 'liar/jwt.libsonnet'` and is optional, like the other
// libraries.
{
  // A compact token of claims signed with key. header adds fields such as kid, or replaces typ.
  sign(claims, key, alg, header={}):: std.native('jwt.sign')(claims, key, alg, header),

  // The token's header and claims, unverified, for inspecting one.
  decode(token):: std.native('jwt.decode')(token),

  // The token checked: signed under one of algs with key, and, when it carries exp or nbf, valid
  // by the mock's clock. key verifies with a PEM public key, certificate, or private key.
  verify(token, key, algs):: std.native('jwt.verify')(token, key, algs),
}
