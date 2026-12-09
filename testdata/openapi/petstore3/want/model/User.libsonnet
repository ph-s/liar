// User, as the spec's components/schemas describes it.
//
// Each field is the spec's own example where it gives one, and a seeded rand.* value
// where it does not. new(fields) merges fields over them, so a route or a fixture names
// only what differs; seed draws another record. This file is where what a record looks
// like changes. Its JSON Schema, which a request body is checked against, is
// ../schema/User.json.

{
  new(fields={}, seed=0):: {
    email: 'john@email.com',
    firstName: 'John',
    id: 10,
    lastName: 'James',
    password: '12345',
    phone: '12345',
    userStatus: 1,
    username: 'theUser',
  } + fields,
}
