package eval

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"

	"github.com/ph-s/liar/internal/httpurl"
	"github.com/ph-s/liar/internal/jsonkind"
)

// urlFields lists what url.parse returns and what url.build accepts. Every
// field is a string, and it is "" if the URL has none. The exception is query,
// which is { name: [values] } and is {} if the URL has none. url.parse decodes
// path, query and fragment, and url.build encodes them again.
var urlFields = []string{"scheme", "host", "port", "path", "query", "fragment"}

func urlNatives() []*jsonnet.NativeFunction {
	return []*jsonnet.NativeFunction{
		newNative("url.parse", ast.Identifiers{"s"}, func(args []any) (any, error) {
			s, err := stringArg("s", args[0])
			if err != nil {
				return nil, err
			}
			u, err := url.Parse(s)
			if err != nil {
				return nil, fmt.Errorf("s: %w", err)
			}
			q, err := url.ParseQuery(u.RawQuery)
			if err != nil {
				return nil, fmt.Errorf("s: the query of %q: %w", s, err)
			}
			query := make(map[string]any, len(q))
			for name, values := range q {
				vs := make([]any, len(values))
				for i, v := range values {
					vs[i] = v
				}
				query[name] = vs
			}
			return map[string]any{
				"scheme":   u.Scheme,
				"host":     u.Hostname(),
				"port":     u.Port(),
				"path":     u.Path,
				"query":    query,
				"fragment": u.Fragment,
			}, nil
		}),
		newNative("url.build", ast.Identifiers{"parts"}, func(args []any) (any, error) {
			parts, ok := args[0].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("parts must be an object, got %s", jsonkind.Of(args[0]))
			}
			return buildURL(parts)
		}),
		// Every byte except RFC 3986's unreserved characters (letters, digits and
		// "-._~") is escaped, and a space is %20. So the result is safe as a path
		// segment, a query name or value, and a fragment alike. This is QueryEscape
		// with its "+" for a space spelled %20. QueryEscape already escapes a literal
		// "+" as %2B, so every "+" that is left is a space.
		newNative("url.encode", ast.Identifiers{"s"}, func(args []any) (any, error) {
			s, err := stringArg("s", args[0])
			if err != nil {
				return nil, err
			}
			return strings.ReplaceAll(url.QueryEscape(s), "+", "%20"), nil
		}),
		newNative("url.isHttp", ast.Identifiers{"s"}, urlIsHTTP),
		// The exact inverse of encode. It decodes %XX, and a "+" stays a "+". The
		// query of url.parse reads "+" as a space, as an HTML form writes it.
		newNative("url.decode", ast.Identifiers{"s"}, func(args []any) (any, error) {
			s, err := stringArg("s", args[0])
			if err != nil {
				return nil, err
			}
			out, err := url.PathUnescape(s)
			if err != nil {
				return nil, fmt.Errorf("s: %w", err)
			}
			return out, nil
		}),
	}
}

// urlIsHTTP reports whether s is a URL that a route's send accepts, by the
// server's own rule. A route that sends to a URL that a client supplied can use
// it to leave out a URL that the server would answer with a 500. A value that
// is not a string is not such a URL, so a missing field reads as false.
func urlIsHTTP(args []any) (any, error) {
	s, ok := args[0].(string)
	if !ok {
		return false, nil
	}
	_, ok = httpurl.Parse(s)
	return ok, nil
}

func buildURL(parts map[string]any) (string, error) {
	for name := range parts {
		if !slices.Contains(urlFields, name) {
			return "", fmt.Errorf("parts has a field %q; the fields are %s", name, strings.Join(urlFields, ", "))
		}
	}
	u := &url.URL{}
	var err error
	if u.Scheme, err = urlPart(parts, "scheme"); err != nil {
		return "", err
	}
	host, err := urlPart(parts, "host")
	if err != nil {
		return "", err
	}
	port, err := urlPort(parts["port"])
	if err != nil {
		return "", err
	}
	u.Host = urlHost(host, port)
	if u.Path, err = urlPart(parts, "path"); err != nil {
		return "", err
	}
	if u.Fragment, err = urlPart(parts, "fragment"); err != nil {
		return "", err
	}
	if u.RawQuery, err = urlQuery(parts["query"]); err != nil {
		return "", err
	}
	return u.String(), nil
}

// urlPart returns the field name of parts, which is a string. It returns "" if
// the field is absent or null.
func urlPart(parts map[string]any, name string) (string, error) {
	switch v := parts[name].(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	default:
		return "", fmt.Errorf("parts.%s must be a string, got %s", name, jsonkind.Of(v))
	}
}

// urlPort returns parts.port, which is a string or a number. It returns "" if
// the field is absent or null.
func urlPort(v any) (string, error) {
	switch p := v.(type) {
	case nil:
		return "", nil
	case string:
		return p, nil
	case float64:
		return strconv.FormatFloat(p, 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("parts.port must be a string or a number, got %s", jsonkind.Of(p))
	}
}

// urlHost returns the URL's host, with its port if there is one.
func urlHost(host, port string) string {
	switch {
	case port != "":
		return net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		return "[" + host + "]" // an IPv6 address, as url.parse returns it
	default:
		return host
	}
}

// urlQuery returns parts.query encoded, with its names sorted. It returns ""
// if the field is absent or null.
func urlQuery(q any) (string, error) {
	if q == nil {
		return "", nil
	}
	obj, ok := q.(map[string]any)
	if !ok {
		return "", fmt.Errorf("parts.query must be an object of names to values, got %s", jsonkind.Of(q))
	}
	values := url.Values{}
	names := make([]string, 0, len(obj))
	for name := range obj {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		vs, err := queryValues(name, obj[name])
		if err != nil {
			return "", err
		}
		values[name] = vs
	}
	return values.Encode(), nil
}

// queryValues accepts one value or an array of values, each a string or a
// number. A number is allowed because a page number is written as one.
func queryValues(name string, v any) ([]string, error) {
	scalar := func(e any) (string, bool) {
		switch e := e.(type) {
		case string:
			return e, true
		case float64:
			return strconv.FormatFloat(e, 'f', -1, 64), true
		}
		return "", false
	}
	if s, ok := scalar(v); ok {
		return []string{s}, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("parts.query.%s must be a string, a number or an array of them, got %s", name, jsonkind.Of(v))
	}
	out := make([]string, len(list))
	for i, e := range list {
		if out[i], ok = scalar(e); !ok {
			return nil, fmt.Errorf("parts.query.%s[%d] must be a string or a number, got %s", name, i, jsonkind.Of(e))
		}
	}
	return out, nil
}
