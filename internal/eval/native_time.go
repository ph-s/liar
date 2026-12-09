package eval

import (
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"

	"github.com/ph-s/liar/internal/jsonkind"
)

// An instant is an RFC 3339 string in UTC, such as "2025-01-01T00:00:00Z".
// Every time.* native that returns an instant returns that form, with a
// fraction of a second only when there is one. JSON has no time type, and a
// string is what an API that a mock stands in for returns. RFC 3339 is also
// what OpenAPI's date-time format is. A number of seconds would read as noise
// in a response. Jsonnet's float64 cannot hold nanoseconds since 1970 exactly.
//
// A duration is Go's syntax, "1h30m" or "-90s", which --timeout already takes,
// or a number of seconds. Go's units stop at hours, so a duration is always an
// exact length. ISO 8601's PT1H30M also has days and months, whose length
// depends on the calendar. That is a different operation from adding seconds.

// timeLayoutHTTP is the name of the HTTP-date layout (RFC 9110's IMF-fixdate).
// It is used for Last-Modified, Expires and Retry-After. Go's own RFC1123
// layout writes "UTC" where HTTP requires "GMT".
const timeLayoutHTTP = "http"

func (v *VM) timeNatives() []*jsonnet.NativeFunction {
	return []*jsonnet.NativeFunction{
		newNative("time.now", ast.Identifiers{}, func([]any) (any, error) {
			return instantString(v.now())
		}),
		newNative("time.parse", ast.Identifiers{"s", "layout"}, func(args []any) (any, error) {
			s, err := stringArg("s", args[0])
			if err != nil {
				return nil, err
			}
			layout, err := layoutArg(args[1])
			if err != nil {
				return nil, err
			}
			t, err := parseTime(s, layout)
			if err != nil {
				return nil, err
			}
			return instantString(t)
		}),
		newNative("time.format", ast.Identifiers{"t", "layout"}, func(args []any) (any, error) {
			t, err := instantArg("t", args[0])
			if err != nil {
				return nil, err
			}
			layout, err := layoutArg(args[1])
			if err != nil {
				return nil, err
			}
			return formatTime(t, layout)
		}),
		newNative("time.add", ast.Identifiers{"t", "duration"}, func(args []any) (any, error) {
			t, err := instantArg("t", args[0])
			if err != nil {
				return nil, err
			}
			d, err := durationArg(args[1])
			if err != nil {
				return nil, err
			}
			return instantString(t.Add(d))
		}),
		newNative("time.diff", ast.Identifiers{"a", "b"}, func(args []any) (any, error) {
			a, err := instantArg("a", args[0])
			if err != nil {
				return nil, err
			}
			b, err := instantArg("b", args[1])
			if err != nil {
				return nil, err
			}
			// Subtract the whole seconds and the nanoseconds separately. a.Sub(b) would
			// saturate at about 292 years.
			return float64(a.Unix()-b.Unix()) + float64(a.Nanosecond()-b.Nanosecond())/1e9, nil
		}),
	}
}

// instantString returns t in the one form that an instant takes in Jsonnet. It
// returns an error for a year that RFC 3339 cannot write, instead of a string
// that does not parse back.
func instantString(t time.Time) (string, error) {
	t = t.UTC()
	if t.Year() < 0 || t.Year() > 9999 {
		return "", fmt.Errorf("the instant falls in year %d, outside the years 0000 to 9999 RFC 3339 can write", t.Year())
	}
	return t.Format(time.RFC3339Nano), nil
}

// ParseInstant parses an instant in the form that time.* takes: RFC 3339, at
// any offset. --clock takes the same form.
func ParseInstant(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not an RFC 3339 instant such as 2025-01-01T00:00:00Z", s)
	}
	return t.UTC(), nil
}

func instantArg(name string, v any) (time.Time, error) {
	s, ok := v.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("%s must be an RFC 3339 string, got %s", name, jsonkind.Of(v))
	}
	t, err := ParseInstant(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", name, err)
	}
	return t, nil
}

// layoutArg returns the layout for v. It returns "" for null, which means the
// RFC 3339 default.
func layoutArg(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "", nil
	case string:
		if v == "" {
			return "", fmt.Errorf("layout is empty; pass null for RFC 3339")
		}
		return v, nil
	default:
		return "", fmt.Errorf("layout must be null, 'http' or a Go layout string such as '2006-01-02', got %s", jsonkind.Of(v))
	}
}

func parseTime(s, layout string) (time.Time, error) {
	switch layout {
	case "":
		t, err := ParseInstant(s)
		if err != nil {
			return time.Time{}, fmt.Errorf("s: %w", err)
		}
		return t, nil
	case timeLayoutHTTP:
		t, err := http.ParseTime(s)
		if err != nil {
			return time.Time{}, fmt.Errorf("s %q is not an HTTP date such as Wed, 01 Jan 2025 00:00:00 GMT", s)
		}
		return t, nil
	default:
		t, err := time.Parse(layout, s)
		if err != nil {
			return time.Time{}, fmt.Errorf("s: %w", err)
		}
		return t, nil
	}
}

func formatTime(t time.Time, layout string) (string, error) {
	switch layout {
	case "":
		return instantString(t)
	case timeLayoutHTTP:
		return t.Format(http.TimeFormat), nil
	default:
		return t.Format(layout), nil
	}
}

func durationArg(v any) (time.Duration, error) {
	switch v := v.(type) {
	case string:
		d, err := time.ParseDuration(v)
		if err != nil {
			return 0, fmt.Errorf("duration %q is not a duration such as 1h30m, 90s or -24h (units ns, us, ms, s, m, h)", v)
		}
		return d, nil
	case float64:
		ns := v * 1e9
		if math.IsNaN(ns) || ns >= math.MaxInt64 || ns < math.MinInt64 {
			return 0, fmt.Errorf("duration %v seconds is outside about ±292 years", v)
		}
		return time.Duration(ns), nil
	default:
		return 0, fmt.Errorf("duration must be a string such as '1h30m' or a number of seconds, got %s", jsonkind.Of(v))
	}
}
