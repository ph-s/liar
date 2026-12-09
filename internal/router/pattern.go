package router

import (
	"fmt"
	"regexp"
	"strings"
)

// Kind is the type of one path segment of a route pattern.
type Kind int

const (
	// KindLiteral is a segment that must match exactly, such as users in
	// /users/{id}.
	KindLiteral Kind = iota
	// KindParam is one whole segment that is bound to a name, such as {id}.
	KindParam
	// KindWildcard is the rest of the path, one or more segments, bound to a
	// name, such as {rest...}. Only the last segment of a pattern can be one.
	KindWildcard
)

// Segment is one "/"-separated piece of a route pattern. For KindLiteral,
// Name is the text to match exactly. For KindParam and KindWildcard, Name is
// the identifier that the request's path map binds.
type Segment struct {
	Kind Kind
	Name string
}

// Pattern is a parsed route pattern, such as "/users/{id}".
type Pattern struct {
	Raw      string
	Segments []Segment
}

var (
	paramRe    = regexp.MustCompile(`^\{([A-Za-z_][A-Za-z0-9_]*)\}$`)
	wildcardRe = regexp.MustCompile(`^\{([A-Za-z_][A-Za-z0-9_]*)\.\.\.\}$`)
)

// ParsePattern parses a route pattern key from the router object.
//
// A pattern must start with "/". Each segment is a literal, a {param} or, for
// the final segment only, a {name...} wildcard. ParsePattern rejects an empty
// segment, such as a leading "//" or a trailing slash. Patterns are always
// exact. Only an incoming request path has its trailing slash ignored (see
// Lookup), never a pattern.
func ParsePattern(raw string) (Pattern, error) {
	if !strings.HasPrefix(raw, "/") {
		return Pattern{}, fmt.Errorf("route pattern %q must start with \"/\"", raw)
	}
	if raw == "/" {
		return Pattern{Raw: raw}, nil
	}

	parts := strings.Split(raw[1:], "/")
	segments := make([]Segment, 0, len(parts))
	names := make(map[string]bool, len(parts))
	for i, part := range parts {
		if part == "" {
			return Pattern{}, fmt.Errorf("route pattern %q has an empty path segment", raw)
		}
		seg, err := parseSegment(part)
		if err != nil {
			return Pattern{}, fmt.Errorf("route pattern %q: %w", raw, err)
		}
		if seg.Kind == KindWildcard && i != len(parts)-1 {
			return Pattern{}, fmt.Errorf("route pattern %q: wildcard %q must be the final segment", raw, part)
		}
		if seg.Kind == KindParam || seg.Kind == KindWildcard {
			if names[seg.Name] {
				return Pattern{}, fmt.Errorf("route pattern %q: duplicate parameter %q", raw, seg.Name)
			}
			names[seg.Name] = true
		}
		segments = append(segments, seg)
	}
	return Pattern{Raw: raw, Segments: segments}, nil
}

func parseSegment(part string) (Segment, error) {
	if m := wildcardRe.FindStringSubmatch(part); m != nil {
		return Segment{Kind: KindWildcard, Name: m[1]}, nil
	}
	if m := paramRe.FindStringSubmatch(part); m != nil {
		return Segment{Kind: KindParam, Name: m[1]}, nil
	}
	if strings.ContainsAny(part, "{}") {
		return Segment{}, fmt.Errorf("malformed parameter in segment %q", part)
	}
	return Segment{Kind: KindLiteral, Name: part}, nil
}

// normalizedForm reduces a pattern to its shape. Literal segments keep their
// text, every param becomes "{}", and every wildcard becomes "{...}". Two
// patterns tie in specificity if and only if their normalized forms are equal.
func normalizedForm(p Pattern) string {
	parts := make([]string, len(p.Segments))
	for i, s := range p.Segments {
		switch s.Kind {
		case KindParam:
			parts[i] = "{}"
		case KindWildcard:
			parts[i] = "{...}"
		default:
			parts[i] = s.Name
		}
	}
	return "/" + strings.Join(parts, "/")
}
