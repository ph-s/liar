// Package rand is the determinism primitive. It has four functions: Int,
// Derive, Pick and Between. Each is a pure function of an integer seed, with no
// clock and no package-level state. Records that a route builds from them are
// byte-identical on every machine and in CI. So a committed assertion such as
// `jsonpath "$.total" == 21851` holds forever.
//
// The arithmetic is the same as the md5-based Jsonnet original. The golden
// test (testdata/golden.json) pins it to values captured from a real Jsonnet
// evaluation. The test does not re-derive them here, because that would make
// it tautological.
package rand
