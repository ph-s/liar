// Values drawn from a seed, for test data that looks varied and is the same on every run. Every
// function takes the seed explicitly, a plain number, and none reads a clock or anything else
// about the machine: the same seed draws the same value on every run, in CI and on a laptop.
//
//   local rand = import 'liar/rand.libsonnet';
//   [{ id: i, age: rand.between(i, 18, 90), tier: rand.pick(rand.derive(i, 1), ['free', 'gold']) }
//    for i in std.range(1, 3)]
//
// This ships inside the binary as `import 'liar/rand.libsonnet'` and is optional, like the other
// libraries.
{
  // An integer in [0, n); n must be a positive whole number.
  int(seed, n):: std.native('rand.int')(seed, n),

  // An independent sub-seed, so two fields drawn from one seed do not move together:
  // rand.derive(seed, 1) for one field, rand.derive(seed, 2) for the next.
  derive(seed, salt):: std.native('rand.derive')(seed, salt),

  // One element of list, chosen by seed; an empty list is an error.
  pick(seed, list):: std.native('rand.pick')(seed, list),

  // An integer in [lo, hi], inclusive at both ends; lo and hi must be whole numbers, lo <= hi.
  between(seed, lo, hi):: std.native('rand.between')(seed, lo, hi),
}
