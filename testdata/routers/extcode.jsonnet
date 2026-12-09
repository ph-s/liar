// Reads a nested field of an ExtCode var: proves an object arrived, which a
// plain string ExtVar could not carry.
{
  '/config': { GET: { body: { debug: std.extVar('config').flags.debug } } },
}
