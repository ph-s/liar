// Imports a file of its own, so the walk follows an import inside an import.
local words = import 'words.libsonnet';

{
  hi(x): words.hi + x,
}
