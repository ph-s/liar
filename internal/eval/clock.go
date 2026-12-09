package eval

import "time"

// DefaultInstant is the time that the mock's clock reads when nothing sets it.
// It is one constant, so time.now() gives the same answer on every run and on
// every machine. It is in the past on purpose. A token that a real client got
// from a real server has an exp in the future and an nbf in the past. A clock
// that is earlier than both rejects neither. A clock in the future would find
// every short-lived token expired.
//
// The instant is chosen to be noticed. April Fools' Day looks made up in any UI
// or snapshot, which suits the timestamp of a mock. Mid-day UTC keeps the
// calendar date the same from UTC-11 to UTC+11. A front end that converts to
// local time then shows the same day. Midnight on January 1st would show the
// year before. Non-zero minutes and seconds show whether a formatter keeps
// them.
var DefaultInstant = time.Date(2025, 4, 1, 12, 34, 56, 0, time.UTC)

// Clock is the mock's clock. It gives the answer of std.native('time.now') and
// the "now" that jwt.verify checks exp and nbf against. The zero Clock is
// frozen at DefaultInstant.
type Clock struct {
	at      time.Time
	set     bool
	real    bool
	started bool
}

// FrozenClock returns a Clock that always reads t.
func FrozenClock(t time.Time) Clock { return Clock{at: t.UTC(), set: true} }

// StartClock returns a Clock frozen at t, the moment liar started (--clock
// start). It reads the same as FrozenClock(t). Only an error that advises
// --clock start tells the two apart.
func StartClock(t time.Time) Clock { return Clock{at: t.UTC(), set: true, started: true} }

// canAdviseStart reports whether an error about a token's time may suggest
// --clock start. It may not if the clock already is the machine's clock, read
// at start or on every call.
func (c Clock) canAdviseStart() bool { return !c.real && !c.started }

// RealClock returns a Clock that reads the machine's clock on every call. A
// route that reads it no longer gives the same answer to the same request.
func RealClock() Clock { return Clock{real: true} }

// now returns the time that the mock's clock reads. If that clock moves, now
// notes it on the evaluation in progress, so a static route that reads it is
// caught.
func (v *VM) now() time.Time {
	if v.clock.real {
		v.cur.readClock = true
	}
	return v.clock.Now()
}

// Now returns the time that the clock reads, in UTC.
func (c Clock) Now() time.Time {
	switch {
	case c.real:
		return time.Now().UTC()
	case c.set:
		return c.at
	default:
		return DefaultInstant
	}
}
