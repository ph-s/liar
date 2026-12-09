// The smallest useful mock: every route serves an imported JSON file as-is.
//
// Nothing here is a function, so every route is a static route and no
// request is ever looked at. `import` parses the file as a value, so the JSON
// lands in the body as data, not as a quoted string: that is `importstr`.
//
// Paths are relative to THIS file, not to the working directory, so
// `liar serve path/to/liar.jsonnet` works from anywhere.
{
  '/users': { GET: { body: import 'data/users.json' } },
  '/settings': { GET: { body: import 'data/settings.json' } },
}
