// Package store holds the data that the mock's routes write. It is one
// in-memory dictionary, collection → key → record, shared by every VM in the
// pool.
//
// The data lives in Go and never in a single VM. Two requests from one client
// can land on different pool slots, and both must see the same data. Real
// session affinity would turn a dev mock into a stateful cluster problem.
//
// A request evaluates against one immutable Snapshot. Its writes are applied
// afterwards, in one Commit, to the version that the evaluation read. If the
// store has moved on since that version, the commit is refused with ErrConflict
// and the caller evaluates again. This is safe because Jsonnet is pure, so
// running a route twice has no side effects.
//
// Readers never block and never see a half-applied write. A Commit builds the
// next snapshot beside the current one and publishes it with one pointer store.
package store
