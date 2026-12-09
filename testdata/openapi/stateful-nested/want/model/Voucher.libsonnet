// Voucher, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/Voucher.json.

{
  new(fields={}, seed=0):: {
    amount: 25,
    code: '3f0c1d2e-0000-4000-8000-000000000001',
  } + fields,
}
