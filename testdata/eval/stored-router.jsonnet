// A router whose routes read the written data.
local api = import 'liar/api.libsonnet';
local store = import 'liar/store.libsonnet';
local pets = api.stored('pets');
{
  store:: { pets: {} },
  '/pets': api.list(pets, 'kind'),
  '/pets/{id}': api.one(pets),
  '/pets/next': { GET(req): { body: { next: store.nextId('pets') } } },
}
