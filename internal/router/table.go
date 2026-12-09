package router

import (
	"fmt"
	"slices"
	"strings"
)

// Entry is one route as a router file declares it. It holds a pattern and the
// methods that the route's value maps to handlers.
type Entry struct {
	Pattern string
	Methods []string
}

// Route is a parsed pattern with the HTTP methods declared for it.
type Route struct {
	Pattern Pattern
	Methods []string
}

// Table is a loaded and validated route table, sorted by specificity.
type Table struct {
	routes   []Route
	warnings []string
}

// ReservedPrefix is the one path prefix that liar answers itself. A mock uses
// it to serve its own state (/_liar/store). A router cannot declare a pattern
// under it, and a request under it never reaches a route.
const ReservedPrefix = "/_liar/"

// Load validates route entries and builds a Table. It rejects:
//   - a malformed pattern (see ParsePattern);
//   - a pattern under ReservedPrefix, or the path of ReservedPrefix itself;
//   - two patterns that tie in specificity. Load rejects them so that the
//     winner is never decided by chance at request time.
//
// The caller checks that a route's value is an object that maps methods to
// handlers, from what the router file evaluated to. Whether a method's value
// is a function or an object can only be checked at evaluation, because
// checking it at load would force every handler.
//
// Load does not validate method names on purpose. A request with an
// unrecognized method gets a 405, not a load-time error. For a method name, or
// a pattern written in the syntax of another router, Load only adds a warning
// (see Warnings). A warning never fails the load.
func Load(entries []Entry) (*Table, error) {
	routes := make([]Route, 0, len(entries))
	seen := make(map[string]string, len(entries)) // normalized form -> raw pattern

	for _, e := range entries {
		pat, err := ParsePattern(e.Pattern)
		if err != nil {
			return nil, err
		}
		if reserved(pat) {
			return nil, fmt.Errorf("route pattern %q: the path prefix %s is reserved for liar's own endpoints, such as %sstore; serve this route under another path", e.Pattern, ReservedPrefix, ReservedPrefix)
		}
		norm := normalizedForm(pat)
		if prev, ok := seen[norm]; ok {
			// Do not advise renaming a parameter. Specificity is computed on
			// the normalized form, which erases parameter names, so a rename
			// gives exactly this error again. Only removing one route or
			// making a segment literal resolves it.
			return nil, fmt.Errorf("ambiguous routes %q and %q: identical specificity, so neither can win; parameter names are not part of matching, so remove one or make a segment literal", prev, e.Pattern)
		}
		seen[norm] = e.Pattern

		routes = append(routes, Route{Pattern: pat, Methods: slices.Clone(e.Methods)})
	}

	slices.SortStableFunc(routes, func(a, b Route) int {
		switch {
		case moreSpecific(a.Pattern, b.Pattern):
			return -1
		case moreSpecific(b.Pattern, a.Pattern):
			return 1
		default:
			return 0
		}
	})
	// Build the warnings after the sort, so a warning's place in the list
	// matches its route's place in the table the reader sees.
	return &Table{routes: routes, warnings: warningsFor(routes)}, nil
}

// Row is one line of the route table, as `liar routes` prints it and the MCP
// routes tool returns it. It holds a method and the pattern that declares it.
type Row struct {
	Method  string `json:"method"`
	Pattern string `json:"pattern"`
}

// Rows returns the table as one Row per method and pattern, so the command and
// the tool cannot list the routes differently. The rows are in specificity
// order, which is the order Lookup tries them. This shows the precedence rule
// in the output and not only in the docs: /users/me comes above /users/{id}
// because it wins. The methods of one pattern are sorted.
func (t *Table) Rows() []Row {
	rows := []Row{}
	for _, route := range t.routes {
		for _, m := range slices.Sorted(slices.Values(route.Methods)) {
			rows = append(rows, Row{Method: m, Pattern: route.Pattern.Raw})
		}
	}
	return rows
}

func rank(k Kind) int {
	switch k {
	case KindLiteral:
		return 2
	case KindParam:
		return 1
	default: // KindWildcard
		return 0
	}
}

// specRank returns the rank of pattern p at segment position i, or -1 if p has
// no segment there. The -1 makes a longer pattern always outrank a shorter one
// (including one that ends in a wildcard) at the first position that the
// shorter pattern lacks.
func specRank(p Pattern, i int) int {
	if i >= len(p.Segments) {
		return -1
	}
	return rank(p.Segments[i].Kind)
}

// moreSpecific reports whether a should sort before b. A literal beats a param,
// and a param beats a wildcard, compared from left to right.
//
// The last step compares the raw strings. It is reached only when a and b have
// identical rank vectors and the same length. Load allows that only if the
// literal text also differs. Equal rank vectors and equal literal text would
// mean equal normalized forms, and Load rejects those as an ambiguous tie.
func moreSpecific(a, b Pattern) bool {
	n := max(len(a.Segments), len(b.Segments))
	for i := range n {
		ra, rb := specRank(a, i), specRank(b, i)
		if ra != rb {
			return ra > rb
		}
	}
	return a.Raw < b.Raw
}

// reserved reports whether the first segment of p is a literal that equals the
// segment of ReservedPrefix. liar answers every request under that segment.
func reserved(p Pattern) bool {
	name := strings.Trim(ReservedPrefix, "/")
	return len(p.Segments) > 0 && p.Segments[0].Kind == KindLiteral && p.Segments[0].Name == name
}
