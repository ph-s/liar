// Message authentication, for the webhook signatures a provider sends and a client checks.
//
//   local crypto = import 'liar/crypto.libsonnet';
//   local body = std.manifestJsonMinified({ event: 'paid' });
//   { headers: { 'X-Signature': 'sha256=' + crypto.hmac('sha256', 'whsec', body).hex }, body: body }
//
// Plain digests are in std already: std.md5, std.sha256, std.sha512.
//
// This ships inside the binary as `import 'liar/crypto.libsonnet'` and is optional, like the
// other libraries.
{
  // The HMAC of message under key with alg ('sha256', 'sha384' or 'sha512'), as
  // { hex, base64, base64url }; base64url is unpadded. key and message are strings, or arrays of
  // bytes such as std.base64DecodeBytes answers.
  hmac(alg, key, message):: std.native('crypto.hmac')(alg, key, message),
}
