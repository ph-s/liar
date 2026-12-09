package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ph-s/liar/internal/jsonpointer"
)

// This file decides what a drawn value must satisfy beyond its type: a string's length and
// pattern, and a number's range and multipleOf. Each is decided at import, so a value the mock
// draws is one that its own schema accepts.

// lengths returns a string schema's minLength and maxLength. hi is -1 if the schema has no
// maxLength.
func lengths(s map[string]any) (lo, hi int) {
	hi = -1
	if v, ok := number(s["minLength"]); ok && v > 0 {
		lo = int(v)
	}
	if v, ok := number(s["maxLength"]); ok && v >= 0 {
		hi = int(v)
	}
	return lo, hi
}

func fits(n, lo, hi int) bool { return n >= lo && (hi < 0 || n <= hi) }

// sizedLabel returns a string drawn after the field's name, sized to fit lo and hi. It is the
// name and a dash, cut or padded to fit, followed by three digits. If three digits do not fit,
// it is digits alone.
func sizedLabel(prefix string, sd seed, lo, hi int) value {
	natural := utf8.RuneCountInString(prefix)
	// between(1, 1000) prints as one to four digits.
	if fits(natural+1, lo, hi) && fits(natural+4, lo, hi) {
		return labelValue{prefix, betweenValue{sd, 1, 1000}}
	}
	width := max(natural+3, lo)
	if hi >= 0 {
		width = min(width, hi)
	}
	if width <= 0 {
		return litValue{""}
	}
	digits := min(width, 3)
	head := []rune(prefix)
	if len(head) > width-digits {
		head = head[:width-digits]
	}
	pad := strings.Repeat("x", width-digits-len(head))
	format := strings.ReplaceAll(string(head)+pad, "%", "%%") + "%0" + strconv.Itoa(digits) + "d"
	return formatValue{format, betweenValue{sd, 0, int64(math.Pow10(digits)) - 1}}
}

// formatWidths holds the least and the greatest number of characters that the value drawString
// draws can have, for each format.
var formatWidths = map[string][2]int{
	"date-time": {20, 20},
	"date":      {10, 10},
	"uuid":      {36, 36},
	"email":     {17, 20},
	"uri":       {21, 24},
	"url":       {21, 24},
}

// patternString returns a string that matches pattern and is lo to hi characters long. The
// second result is false if it finds none. It reads pattern as RE2, as the validator does, and
// matches the string against pattern before it returns the string. A pattern that RE2 cannot
// read (a lookahead or a backreference) has no result.
func patternString(pattern string, lo, hi int) (string, bool) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", false
	}
	matcher, err := regexp.Compile(pattern)
	if err != nil {
		return "", false
	}
	// Try the shortest string first. While the string is too short, try one with the
	// repetitions stretched by as many characters as are missing.
	for extra := 0; extra <= max(lo, 1); extra++ {
		budget := extra
		s, ok := generate(re, &budget)
		if !ok {
			return "", false
		}
		n := utf8.RuneCountInString(s)
		if fits(n, lo, hi) && matcher.MatchString(s) {
			return s, true
		}
		if hi >= 0 && n > hi {
			return "", false
		}
	}
	return "", false
}

// generate returns a string that re matches. Each repetition has its least count, except that
// the first repetitions with room to grow take what is left of extra. Each alternation uses
// its first branch that can be written.
func generate(re *syntax.Regexp, extra *int) (string, bool) {
	switch re.Op {
	case syntax.OpNoMatch:
		return "", false
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return "", true
	case syntax.OpLiteral:
		return string(re.Rune), true
	case syntax.OpCharClass:
		r, ok := classRune(re.Rune)
		return string(r), ok
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return "a", true
	case syntax.OpCapture:
		return generate(re.Sub[0], extra)
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		return generateRepeat(re, extra)
	case syntax.OpConcat:
		return generateConcat(re.Sub, extra)
	case syntax.OpAlternate:
		for _, sub := range re.Sub {
			if s, ok := generate(sub, extra); ok {
				return s, true
			}
		}
	}
	return "", false
}

// generateRepeat returns re's one sub-expression written as many times as repetitions
// returns.
func generateRepeat(re *syntax.Regexp, extra *int) (string, bool) {
	count := repetitions(re, extra)
	var b strings.Builder
	for range count {
		s, ok := generate(re.Sub[0], extra)
		if !ok {
			return "", false
		}
		b.WriteString(s)
	}
	return b.String(), true
}

// repetitions returns how many times the repetition re writes its sub-expression. That is its
// least count. If it has room for more, the count also includes as much of extra as fits, and
// repetitions takes that amount from extra.
func repetitions(re *syntax.Regexp, extra *int) int {
	least, most := 0, -1
	switch re.Op {
	case syntax.OpPlus:
		least = 1
	case syntax.OpQuest:
		most = 1
	case syntax.OpRepeat:
		least, most = re.Min, re.Max
	}
	room := most - least
	if most >= 0 && room <= 0 {
		return least
	}
	take := *extra
	if most >= 0 {
		take = min(take, room)
	}
	*extra -= take
	return least + take
}

// generateConcat returns each of subs written one after the other.
func generateConcat(subs []*syntax.Regexp, extra *int) (string, bool) {
	var b strings.Builder
	for _, sub := range subs {
		s, ok := generate(sub, extra)
		if !ok {
			return "", false
		}
		b.WriteString(s)
	}
	return b.String(), true
}

// classRune returns a rune from a character class, which is given as pairs of bounds. It
// prefers a letter or a digit, so that a value reads as text. Otherwise it returns the first
// printable rune.
func classRune(ranges []rune) (rune, bool) {
	in := func(r rune) bool {
		for i := 0; i+1 < len(ranges); i += 2 {
			if r >= ranges[i] && r <= ranges[i+1] {
				return true
			}
		}
		return false
	}
	for _, r := range "aA0_-" {
		if in(r) {
			return r, true
		}
	}
	for i := 0; i+1 < len(ranges); i += 2 {
		if r := max(ranges[i], ' '); r <= ranges[i+1] {
			return r, true
		}
	}
	return 0, false
}

// numberRange is what a number schema allows, read as 2020-12 defines it: an exclusive bound
// is a number. It also reads 3.0's boolean form, for a schema that convert30 has not seen.
type numberRange struct {
	lo, hi           float64
	hasLo, hasHi     bool
	loExcl, hiExcl   bool
	step             float64 // multipleOf, or 0
	integer, hasStep bool
}

func rangeOf(s map[string]any) numberRange {
	var r numberRange
	r.lo, r.hasLo = number(s["minimum"])
	r.hi, r.hasHi = number(s["maximum"])
	if v, ok := number(s["exclusiveMinimum"]); ok && (!r.hasLo || v >= r.lo) {
		r.lo, r.hasLo, r.loExcl = v, true, true
	} else if b, _ := s["exclusiveMinimum"].(bool); b && r.hasLo {
		r.loExcl = true
	}
	if v, ok := number(s["exclusiveMaximum"]); ok && (!r.hasHi || v <= r.hi) {
		r.hi, r.hasHi, r.hiExcl = v, true, true
	} else if b, _ := s["exclusiveMaximum"].(bool); b && r.hasHi {
		r.hiExcl = true
	}
	if m, ok := number(s["multipleOf"]); ok && m > 0 {
		r.step, r.hasStep = m, true
	}
	r.integer = schemaType(s) == "integer"
	return r
}

func (r numberRange) admits(v float64) bool {
	switch {
	case r.hasLo && (v < r.lo || r.loExcl && v == r.lo):
		return false
	case r.hasHi && (v > r.hi || r.hiExcl && v == r.hi):
		return false
	case r.integer && v != math.Trunc(v):
		return false
	case r.hasStep:
		// This is the validator's own test, so a value that passes here also passes there.
		if _, f := math.Modf(v / r.step); f != 0 {
			return false
		}
	}
	return true
}

// numberValue returns a number that s allows. It draws from a range of whole numbers, or of
// whole multiples of an integer multipleOf. Otherwise it writes the first value that the
// schema admits as a literal. It does not draw a fraction and multiply it in Jsonnet, because
// the result would not pass the validator's own multipleOf test (0.07 / 0.01 is not a whole
// number in floating point).
func numberValue(s map[string]any, sd seed) value {
	r := rangeOf(s)
	lo, hi := bounds(s)
	if !r.hasStep || r.step == math.Trunc(r.step) {
		step := int64(1)
		if r.hasStep {
			step = saturatingInt64(r.step)
		}
		klo, khi := ceilDiv(lo, step), floorDiv(hi, step)
		if klo <= khi && r.admits(float64(klo*step)) && r.admits(float64(khi*step)) {
			switch {
			case klo == khi:
				return litValue{float64(klo * step)}
			case step == 1:
				return betweenValue{sd, klo, khi}
			}
			return scaledValue{betweenValue{sd, klo, khi}, step}
		}
	}
	if v, ok := firstAdmitted(r); ok {
		return litValue{v}
	}
	return litValue{float64(lo)}
}

// firstAdmitted returns the least value that r admits and that a JSON number writes exactly.
// If r has a step, the value is a multiple of the step above the lower bound. Otherwise it is
// the middle of the bounds.
func firstAdmitted(r numberRange) (float64, bool) {
	if r.hasStep {
		start := 0.0
		if r.hasLo {
			start = math.Ceil(r.lo / r.step)
		} else if r.hasHi {
			start = math.Floor(r.hi/r.step) - 1
		}
		for k := start; k < start+64; k++ {
			v, err := strconv.ParseFloat(strconv.FormatFloat(k*r.step, 'g', 15, 64), 64)
			if err == nil && r.admits(v) {
				return v, true
			}
		}
		return 0, false
	}
	mid := 1.0
	switch {
	case r.hasLo && r.hasHi:
		mid = (r.lo + r.hi) / 2
	case r.hasLo:
		mid = r.lo + 1
	case r.hasHi:
		mid = r.hi - 1
	}
	return mid, r.admits(mid)
}

func ceilDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) == (b < 0) {
		q++
	}
	return q
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// patternWarnings warns about each string that the mock draws a value for, if no string was
// found to match its pattern (see patternString). It covers the models' fields, the strings a
// response answers, and the strings a response header holds. The value drawn instead may not
// match, and the data check reports a record in data/ that does not match. It skips a request
// body's schema, which is only checked and never drawn from.
func (a *analyzer) patternWarnings(entries []pathEntry) {
	components := obj(obj(a.spec.root["components"])["schemas"])
	for _, name := range slices.Sorted(maps.Keys(components)) {
		a.walkPatterns(components[name], pointer("components", "schemas", name), "", "components/schemas/"+name)
	}
	for _, e := range entries {
		if e.why != "" {
			continue
		}
		for _, method := range e.methods {
			responses := obj(e.op(method)["responses"])
			for _, code := range slices.Sorted(maps.Keys(responses)) {
				resp, err := a.spec.deref(responses[code])
				if err != nil || resp == nil {
					continue
				}
				a.responsePatterns(e.path, method, code, resp)
			}
		}
	}
}

// responsePatterns warns, as patternWarnings does, about the strings that a response of method
// on path answers or holds in a header. It skips a string if the spec gives an example to
// answer with instead.
func (a *analyzer) responsePatterns(path, method, code string, resp map[string]any) {
	at := opAt{path, method}
	mt, media, isJSON := pickMedia(obj(resp["content"]))
	if _, has := exampleOf(a.spec, media, isJSON); !has {
		a.walkPatterns(media["schema"], opPointer(path, method, "responses", code, "content", mt, "schema"), "", at.op())
	}
	headers := obj(resp["headers"])
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		h, err := a.spec.deref(headers[name])
		if err != nil || h == nil {
			continue
		}
		if _, has := exampleOf(a.spec, h, false); !has {
			a.walkPatterns(h["schema"], opPointer(path, method, "responses", code, "headers", name, "schema"), name, at.op())
		}
	}
}

// walkPatterns warns about each string under s, at ptr, whose pattern no drawn value matches.
// It does not follow a reference. It walks what the reference names where that is declared.
func (a *analyzer) walkPatterns(s any, ptr, field, where string) {
	sm := obj(s)
	if sm == nil || sm["$ref"] != nil || sm["enum"] != nil {
		return
	}
	if _, ok := given(sm); ok {
		return
	}
	if p := str(sm["pattern"]); p != "" && schemaType(sm) == "string" {
		lo, hi := lengths(sm)
		if _, ok := patternString(p, lo, hi); !ok {
			name := cmp.Or(field, "the value")
			a.warn(Warning{Pointer: ptr, Op: where, Msg: fmt.Sprintf(
				"%s: no string was found to match its pattern %s, so the value drawn for it may not; liar check reports a record in data/ that does not", name, p)})
		}
	}
	props := obj(sm["properties"])
	for _, k := range slices.Sorted(maps.Keys(props)) {
		a.walkPatterns(props[k], ptr+"/properties/"+jsonpointer.Escape(k), k, where)
	}
	a.walkPatterns(sm["items"], ptr+"/items", field, where)
	a.walkPatterns(sm["additionalProperties"], ptr+"/additionalProperties", mapKey, where)
	for _, k := range []string{"allOf", "oneOf", "anyOf"} {
		for i, sub := range asList(sm[k]) {
			a.walkPatterns(sub, ptr+"/"+k+"/"+strconv.Itoa(i), field, where)
		}
	}
}
