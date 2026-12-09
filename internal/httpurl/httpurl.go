// Package httpurl holds the one rule for the URL that the send or proxy of a
// route names: it must be an absolute http or https URL. The server holds a send
// to this rule. url.isHttp answers it to a route, so a route can leave out a
// request that the server would refuse. One rule in one place keeps the two
// from drifting apart.
package httpurl

import "net/url"

// Parse returns s as a URL. It also reports whether s is an absolute http or
// https URL with a host.
func Parse(s string) (*url.URL, bool) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	return u, true
}
