package router

import (
	"cmp"
	"slices"
	"strings"
)

// These are the costs of aligning a request path with a pattern, segment by
// segment. A segment that one side has and the other lacks costs gapCost. So a
// path with a prefix the table does not have, /api/users against /users, is
// one gap away. A misspelt literal costs typoCost, which is less than a gap,
// because it is almost certainly the segment meant and not an extra one. A
// literal and an unrelated segment never pair. Dropping one and adding the
// other costs the same, 2*gapCost.
const (
	gapCost  = 2
	typoCost = 1
)

// Nearest returns up to limit patterns that are closest to a path that Lookup
// matched to no route. The closest comes first. A 404 can use the list to
// point at the route the caller probably meant. path is the escaped request
// path, as Lookup takes it.
//
// Closeness is an edit distance over segments. A {param} stands for any one
// segment and a {name...} wildcard for one or more, both at no cost, because
// that is what they match. A pattern qualifies only if one of its literal
// segments equals a segment of the path or is a typo of one. Without that
// rule, every pattern with a {param} would be "near" any path of about its
// length (/nope is one gap from /users/{id}), and a list of everything says
// nothing. So a path that shares no literal with the table gets an empty
// list, which is the honest answer.
//
// The method plays no part. Matching is path-first, so a 404 is about the path
// alone. Patterns at equal distance keep the table's order, most specific
// first, so the result is the same every time for a given router file.
func (t *Table) Nearest(path string, limit int) []string {
	segs, ok := splitPath(path)
	if !ok || limit <= 0 {
		return nil
	}
	words := make([][]rune, len(segs))
	for i, s := range segs {
		words[i] = []rune(strings.ToLower(s))
	}

	type near struct {
		pattern string
		cost    int
	}
	var found []near
	for _, r := range t.routes {
		if cost, ok := distance(r.Pattern, segs, words); ok {
			found = append(found, near{r.Pattern.Raw, cost})
		}
	}
	slices.SortStableFunc(found, func(a, b near) int { return cmp.Compare(a.cost, b.cost) })

	out := make([]string, min(limit, len(found)))
	for i := range out {
		out[i] = found[i].pattern
	}
	return out
}

// distance aligns p with the request's segments and returns the cost of the
// cheapest alignment. The second result is false if no literal of p relates to
// any segment (see Nearest). words are the segments in lowercase, for isTypo.
func distance(p Pattern, segs []string, words [][]rune) (int, bool) {
	// pair[j][i] is the cost of pattern segment j standing for request
	// segment i. It is -1 if a literal and that segment are unrelated.
	pair := make([][]int, len(p.Segments))
	related := false
	for j, ps := range p.Segments {
		pair[j] = make([]int, len(segs))
		if ps.Kind != KindLiteral {
			continue // The cost is already 0: a parameter or a wildcard takes any segment.
		}
		lit := []rune(strings.ToLower(ps.Name))
		for i := range segs {
			switch {
			case ps.Name == segs[i]:
				related = true
			case isTypo(lit, words[i]):
				pair[j][i] = typoCost
				related = true
			default:
				pair[j][i] = -1
			}
		}
	}
	if !related {
		return 0, false
	}

	// prev and cur are rows of the usual edit-distance table. Each cell is the
	// cost of aligning the first i request segments with the first j pattern
	// segments.
	m := len(p.Segments)
	prev, cur := make([]int, m+1), make([]int, m+1)
	for j := range prev {
		prev[j] = j * gapCost
	}
	for i := 1; i <= len(segs); i++ {
		cur[0] = i * gapCost
		for j := 1; j <= m; j++ {
			best := min(prev[j], cur[j-1]) + gapCost
			switch c := pair[j-1][i-1]; {
			case p.Segments[j-1].Kind == KindWildcard:
				// The wildcard takes this segment as its first segment or as one more.
				best = min(best, prev[j-1], prev[j])
			case c >= 0:
				best = min(best, prev[j-1]+c)
			}
			cur[j] = best
		}
		prev, cur = cur, prev
	}
	return prev[m], true
}

// isTypo reports whether two lowercased segments differ by at most a third of
// the characters of the longer one. The distance is the optimal string
// alignment distance. An insertion, a deletion, a substitution and a swap of
// two adjacent characters each count one.
//
// A third lets "usres" and "user" stand for "users". It also stops a segment of
// one or two characters from being a typo of every other short segment, such as
// v1 for v2 or me for my. A difference in case alone is distance zero, so
// /Users counts as a typo of /users. Matching does not treat it as an exact
// match.
func isTypo(a, b []rune) bool {
	longer := max(len(a), len(b))
	// The distance is at least the difference in length. Check that first, so
	// a request segment of any length is rejected against a short literal
	// without running the distance computation.
	if 3*(longer-min(len(a), len(b))) > longer {
		return false
	}
	return 3*osa(a, b) <= longer
}

// osa is the optimal string alignment distance between a and b.
func osa(a, b []rune) int {
	// Three rows, because a transposition reaches back two rows.
	back, prev, cur := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			sub := 1
			if a[i-1] == b[j-1] {
				sub = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+sub)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], back[j-2]+1)
			}
		}
		back, prev, cur = prev, cur, back
	}
	return prev[len(b)]
}
