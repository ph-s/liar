package coverage

import "net/http"

// Mock is the mock that the tests run against, as liar serve answers it. The package declares
// this interface instead of importing the server. A test needs only two things: a request
// answered, and a record of what the mock sent. cmd/liar holds the server that provides both.
type Mock interface {
	// Reset puts the store back to what data/ seeds, as DELETE /_liar/store does.
	Reset()
	// Do answers one request.
	Do(req *http.Request) Answer
	// Sends returns the requests that the mock sent because a route's send asked for them. A
	// request is listed once it has been made or has failed.
	Sends() []Sent
}

// Answer is what the mock answered to one request.
type Answer struct {
	// ID tells the request apart from the others. Sent.After refers to it.
	ID     uint64
	Status int
	Header http.Header
	Body   string
	// Cut is true if Body is shorter than what the mock answered. A cut body is not checked
	// against a schema.
	Cut bool
	// Method and Pattern name the route that the request matched. Both are empty if it
	// matched none.
	Method, Pattern string
}

// Sent is one request that the mock sent. After is the ID of the request whose answer it
// followed.
type Sent struct {
	After  uint64
	Method string
}
