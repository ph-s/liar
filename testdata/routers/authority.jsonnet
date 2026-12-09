// An absolute link back to the mock, on whatever port it runs: systest/authority.hurl.
{
  '/users/{id}': {
    GET(req): {
      headers: { Location: req.scheme + '://' + req.authority + '/users/' + req.path.id },
      body: { authority: req.authority, host: req.host },
    },
  },
}
