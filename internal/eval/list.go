package eval

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"
)

// readings returns the values that a list filter's query string matches in a
// record's field. They are the string itself, then the number and the boolean
// that it spells, where it spells one. A query value is always a string, and a
// record may hold a number or a boolean. So `?id=2` finds `"id": 2`,
// `?price=9.5` finds `"price": 9.5` and `?active=false` finds `"active":
// false`.
//
// A leading zero spells no number that a record would hold (`02` is not 2), and
// neither does an exponent. The reading is the one that a client means by an id
// or an amount.
//
// This is the one definition of what the filter of liar/api matches. A list
// over a stored collection filters in Go with it (std.native('store.list')). A
// list over a static document has rows that are already Jsonnet values. It
// compares each row's field with what std.native('api.readings') returns.
// Either way, a field matches when it equals one of these values.
func readings(want string) []any {
	out := []any{want}
	if n, ok := numberReading(want); ok {
		out = append(out, n)
	}
	switch want {
	case "true":
		out = append(out, true)
	case "false":
		out = append(out, false)
	}
	return out
}

// numberReading returns the number that want spells, and whether it spells one.
// A number is an optional minus, decimal digits, and an optional fraction. The
// digits have no leading zero, except in "0" itself. A fraction is a point and
// at least one digit. "-0" spells no number, because a client that sends it
// means the string.
func numberReading(want string) (float64, bool) {
	digits := want
	if len(digits) > 0 && digits[0] == '-' {
		digits = digits[1:]
	}
	whole, frac, fractional := strings.Cut(digits, ".")
	if whole == "" || (whole[0] == '0' && len(whole) > 1) || want == "-0" || fractional && frac == "" {
		return 0, false
	}
	for _, part := range []string{whole, frac} {
		for i := range len(part) {
			if part[i] < '0' || part[i] > '9' {
				return 0, false
			}
		}
	}
	n, err := strconv.ParseFloat(want, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// readingsNative returns the native function that std.native('api.readings') names.
func readingsNative() *jsonnet.NativeFunction {
	params := ast.Identifiers{"value"}
	return &jsonnet.NativeFunction{
		Name:   "api.readings",
		Params: params,
		Func: func(args []any) (any, error) {
			if err := arity("api.readings", params, args); err != nil {
				return nil, err
			}
			want, ok := args[0].(string)
			if !ok {
				return nil, fmt.Errorf("std.native('api.readings'): value must be a string, got %T", args[0])
			}
			return readings(want), nil
		},
	}
}

// listArgs reads the arguments of store.list after the collection. They are the
// field to filter on and the query value, both null for no filter. Then come
// the offset and the limit, which are whole numbers.
func listArgs(args []any) (field string, values []any, offset, limit int, err error) {
	switch f := args[1].(type) {
	case nil:
		if args[2] != nil {
			return "", nil, 0, 0, fmt.Errorf("std.native('store.list'): value must be null when field is, got %T", args[2])
		}
	case string:
		want, ok := args[2].(string)
		if !ok {
			return "", nil, 0, 0, fmt.Errorf("std.native('store.list'): value must be a string, a query value, got %T", args[2])
		}
		if f == "" {
			return "", nil, 0, 0, fmt.Errorf("std.native('store.list'): field must not be empty; pass null for no filter")
		}
		field, values = f, readings(want)
	default:
		return "", nil, 0, 0, fmt.Errorf("std.native('store.list'): field must be a string or null, got %T", args[1])
	}
	if offset, err = wholeArg("offset", args[3]); err != nil {
		return "", nil, 0, 0, err
	}
	if limit, err = wholeArg("limit", args[4]); err != nil {
		return "", nil, 0, 0, err
	}
	return field, values, offset, limit, nil
}

// wholeArg returns a whole number, held within ±2^53. So a `?limit=` of twenty
// digits is a very large page, not an overflow.
func wholeArg(name string, v any) (int, error) {
	n, ok := v.(float64)
	if !ok || n != math.Trunc(n) {
		return 0, fmt.Errorf("std.native('store.list'): %s must be a whole number, got %v", name, v)
	}
	const bound = 1 << 53
	return int(max(-bound, min(n, bound))), nil
}
