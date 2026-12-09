// Fixture for interrupt_test.go's proof that an import interrupted mid-force
// is not left poisoned (go-jsonnet's cachedThunk, thunks.go, only remembers a
// value once forcing it succeeds): a route whose whole body is forcing
// slow-import.jsonnet's value.
{
  '/import-slow': {
    GET(req): { body: { sum: import 'slow-import.jsonnet' } },
  },
}
