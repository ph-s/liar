package eval

import "errors"

// Error wraps a Jsonnet evaluation failure. Its message is the formatter
// output verbatim, with the file, line and import stack intact. Do not wrap it
// in fmt.Errorf with a prefix. A prefix would hide the file:line that a user
// needs to fix their router.
type Error struct {
	Msg string
	// Hint is what liar can add about the error. A caller prints it as a line
	// of its own after Msg (HintPrefix) and never inside Msg. It is "" if there
	// is nothing to add.
	Hint string
	// Rejected is true if a route raised the error on purpose, with
	// http.reject, to say that the request breaks what the route accepts. The
	// error is then the client's, not the file's. Msg is still Jsonnet's
	// verbatim text.
	Rejected bool
}

func (e *Error) Error() string {
	return e.Msg
}

// InternalError is a failure of liar itself and not of the Jsonnet it was asked
// to evaluate. Examples are a panic that go-jsonnet recovered, and a request or
// result that liar could not encode or decode. It is separate from *Error
// because the two are reported differently. The author must fix a Jsonnet
// error, and it is printed verbatim. An internal error is a bug to report. Its
// detail (a Go stack) goes to stderr. A client must not read it as if its
// router were at fault.
type InternalError struct {
	Err error
}

func (e *InternalError) Error() string { return e.Err.Error() }
func (e *InternalError) Unwrap() error { return e.Err }

// Rejected reports whether err is an error that a route raised on purpose with
// http.reject.
func Rejected(err error) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Rejected
}
