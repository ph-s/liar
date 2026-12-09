// A router that reads a variable while it loads, which liar test binds with --var as every
// command that loads a router does. Without it the router does not load.
{ [std.extVar('base') + '/greeting']: { GET: { body: { text: 'hi' } } } }
