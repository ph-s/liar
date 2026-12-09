// Verifies an ExtVar set on the VM reaches the liar file.
{
  '/config': { GET: { body: { env: std.extVar('env') } } },
}
