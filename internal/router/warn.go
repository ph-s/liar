package router

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Warnings returns one line for each thing that loaded but is almost certainly
// not what the author of the router meant. The lines are in the order that
// Routes lists the routes.
//
// There are two cases, and both are habits from Express. Both are legal in
// liar. A warning never fails a load and never changes an exit code. liar
// serves the router exactly as written. The line only says what the author
// probably meant to write. Without it, the author would get a puzzling 404 or
// 405 at request time, with nothing that points back at the file.
func (t *Table) Warnings() []string { return slices.Clone(t.warnings) }

// WithWarnings returns t with extra added to the end of its warnings, after
// the warnings of the routes. The extra warnings are what the checks of the
// router found in the data it serves from.
func (t *Table) WithWarnings(extra []string) *Table {
	if len(extra) == 0 {
		return t
	}
	return &Table{routes: t.routes, warnings: append(slices.Clone(t.warnings), extra...)}
}

// standardMethods is the list that a declared method name is compared with, to
// find a difference in case alone. Every method name routes, because the
// extensions of a real API are as legitimate as the standard methods. So a
// name that is not in this list in any case (PROPFIND, PURGE, a name of the
// API's own) never gets a warning. Only a name that becomes a standard method
// when it is uppercased gets one.
var standardMethods = []string{"CONNECT", "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "QUERY", "TRACE"}

func warningsFor(routes []Route) []string {
	var out []string
	for _, r := range routes {
		if segs, fixed := expressSegments(r.Pattern); len(segs) > 0 {
			out = append(out, expressWarning(r.Pattern.Raw, segs, fixed))
		}
		for _, m := range slices.Sorted(slices.Values(r.Methods)) {
			up := strings.ToUpper(m)
			if up == m || !slices.Contains(standardMethods, up) {
				continue
			}
			out = append(out, fmt.Sprintf(
				"route %q: method %q is matched exactly, so a %s request never reaches it; if the API has no method named %q, write %q instead",
				r.Pattern.Raw, m, up, m, up))
		}
	}
	return out
}

func expressWarning(raw string, segs []string, fixed string) string {
	quoted := make([]string, len(segs))
	for i, s := range segs {
		quoted[i] = strconv.Quote(s)
	}
	if len(segs) == 1 {
		return fmt.Sprintf("route %q: segment %s is Express syntax and matches literally here; write %q instead", raw, quoted[0], fixed)
	}
	return fmt.Sprintf("route %q: segments %s are Express syntax and match literally here; write %q instead", raw, strings.Join(quoted, ", "), fixed)
}

// expressSegments returns the segments of p that Express reads as a parameter
// or a splat but liar reads as literal text. It also returns p rewritten in
// the syntax of liar. A segment counts only if the Express marker is at its
// start, so a literal that only contains ":" or "*" is left alone.
func expressSegments(p Pattern) (found []string, fixed string) {
	used := make(map[string]bool, len(p.Segments))
	for _, s := range p.Segments {
		if s.Kind != KindLiteral {
			used[s.Name] = true
		}
	}

	parts := make([]string, len(p.Segments))
	for i, s := range p.Segments {
		if s.Kind == KindParam {
			parts[i] = "{" + s.Name + "}"
			continue
		}
		if s.Kind == KindWildcard {
			parts[i] = "{" + s.Name + "...}"
			continue
		}
		parts[i] = s.Name
		name, ok := expressName(s.Name)
		if !ok {
			continue
		}
		found = append(found, s.Name)
		name = freeName(name, used)
		// A wildcard must be the final segment (see ParsePattern). So
		// suggest a parameter for a splat anywhere else. It captures the one
		// segment at that position, not nothing, and the suggested pattern
		// loads.
		if strings.HasPrefix(s.Name, "*") && i == len(p.Segments)-1 {
			parts[i] = "{" + name + "...}"
		} else {
			parts[i] = "{" + name + "}"
		}
	}
	if found == nil {
		return nil, ""
	}
	return found, "/" + strings.Join(parts, "/")
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*`)

// expressName returns the name to suggest for an Express segment. The second
// result is false if the segment is not an Express segment. The name from
// Express is kept wherever there is one, so the suggested pattern reads as the
// route of the author with its syntax corrected, not as a different route. A
// bare ":" names nothing, so it is a literal like any other.
func expressName(part string) (string, bool) {
	var rest, fallback string
	switch {
	case strings.HasPrefix(part, ":") && len(part) > 1:
		rest, fallback = part[1:], "param"
	case strings.HasPrefix(part, "*"):
		rest, fallback = part[1:], "rest"
	default:
		return "", false
	}
	if name := identRe.FindString(rest); name != "" {
		return name, true
	}
	return fallback, true
}

// freeName returns name, or name with a number added, so that it differs from
// every name in used. It records the result in used. A duplicate parameter is
// a load error, and a suggestion that does not load is worse than no
// suggestion.
func freeName(name string, used map[string]bool) string {
	candidate := name
	for i := 2; used[candidate]; i++ {
		candidate = name + strconv.Itoa(i)
	}
	used[candidate] = true
	return candidate
}
