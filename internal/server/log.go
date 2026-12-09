package server

import (
	"fmt"

	"github.com/ph-s/liar/internal/loader"
	"github.com/ph-s/liar/internal/router"
)

// summary returns the one line that logs a request. The opener line of -v
// carries the same text after "* ". A status of 0 means that the client went
// away before anything was written. recorder sets the marker only together
// with the status, so that case never carries a marker.
func (x exchange) summary() string {
	if x.status == 0 {
		return fmt.Sprintf("%s %s - (client gone) %s", x.method, x.target, x.elapsed)
	}
	// If a marker is present, it tells a 500 of liar from a 500 of a route. A
	// bare status line came from the router file.
	marker := ""
	if x.marker != "" {
		marker = fmt.Sprintf(" [liar:%s]", x.marker)
	}
	return fmt.Sprintf("%s %s %d %s%s", x.method, x.target, x.status, x.elapsed, marker)
}

// logNotice, logWarn and logError write the operational events of the server.
// These are a reload, a store reset, a stopped evaluation, and the errors of a
// load. Each event is one line: "liar: " and the message, with no time or
// level. The reader is a person at a terminal, and the line is the whole event.
// -q drops the notices and keeps the warnings and errors.
//
// The request lines and the blocks of -v are written through writeLog too,
// under the same logMu, so an event never lands inside a -v block. They are a
// transcript of the traffic, laid out like the output of curl, not events.
func (s *Server) logNotice(msg string) {
	if s.opts.Log != LogQuiet {
		s.writeLog("liar: " + msg + "\n")
	}
}

func (s *Server) logWarn(msg string) { s.writeLog("liar: " + msg + "\n") }

// logError writes msg bare, because it is Jsonnet output and is passed through
// verbatim.
func (s *Server) logError(msg string) { s.writeLog(msg + "\n") }

// warn reports the warnings of a table that the server just loaded. -q does not
// silence them. They are repeated after a reload, because the file that was
// warned about is the file that just changed.
//
// The block is one write under logMu. It is not one event for each
// warning. A reload runs while other requests are answered, and their lines
// would otherwise land between two warnings of one load. A warning prints at
// every level.
func (s *Server) warn(table *router.Table) {
	if block := loader.FormatWarnings(table.Warnings()); block != "" {
		s.writeLog(block)
	}
}
