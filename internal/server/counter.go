package server

import (
	"sync"

	"github.com/ph-s/liar/internal/eval"
)

// counters numbers the requests that reach a route, for req.count. It belongs
// to the Server beside the store, and not to the pool. A reload that keeps the
// data therefore keeps counting too. reset is called where the store is reset.
//
// The zero value is ready to use.
type counters struct {
	mu sync.Mutex
	// epoch counts resets, so a countTicket can tell that its number is from
	// before a reset.
	epoch  uint64
	server uint64
	route  map[string]uint64
	method map[routeMethod]uint64
}

type routeMethod struct{ pattern, method string }

// countTicket is the number that one request took. A request that starts over
// against a reloaded router keeps the ticket, so it does not take a second
// number. The ticket is void if the counters have been reset since, or if the
// request now runs a different route.
type countTicket struct {
	held            bool
	pattern, method string
	epoch           uint64
	count           eval.Count
}

// next counts one request to pattern under method. It is called once for each
// request, before transact. A route that is evaluated again after a lost commit
// then sees the same numbers as the first time.
func (c *counters) next(t *countTicket, pattern, method string) eval.Count {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t.held && t.pattern == pattern && t.method == method && t.epoch == c.epoch {
		return t.count
	}
	if c.route == nil {
		c.route = map[string]uint64{}
		c.method = map[routeMethod]uint64{}
	}
	k := routeMethod{pattern, method}
	c.server++
	c.route[pattern]++
	c.method[k]++
	n := eval.Count{Server: c.server, Route: c.route[pattern], Method: c.method[k]}
	*t = countTicket{held: true, pattern: pattern, method: method, epoch: c.epoch, count: n}
	return n
}

func (c *counters) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epoch++
	c.server, c.route, c.method = 0, nil, nil
}
