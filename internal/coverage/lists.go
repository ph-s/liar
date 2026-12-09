package coverage

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ph-s/liar/internal/openapi"
)

// listShows reports whether the records that a list answered show el, a list element, for the
// parameters that st sent. A filter is shown by a non-empty list in which every record holds
// the value sent. A sort is shown by two or more records in the order the value asks for. A
// page is shown by a non-empty page that is no longer than the size sent. A status alone is
// not enough, because it would count a list that ignores the parameter.
func listShows(el openapi.Element, st stepRun) bool {
	items, ok := records(st.answer, el.Wrap)
	if !ok || len(items) == 0 {
		return false
	}
	kind, param, _ := strings.Cut(el.Name, " ")
	switch kind {
	case "filter":
		want := st.query[param]
		for _, it := range items {
			if !holds(it, param, want) {
				return false
			}
		}
		return true
	case "sort":
		return len(items) >= 2 && sorted(items, st.query.Get(param))
	case "page":
		if n, err := strconv.Atoi(st.query.Get(el.Size)); el.Size != "" && err == nil {
			return len(items) <= n
		}
		return true
	}
	return false
}

// records returns the records in a list answer: its JSON body, or the field that wrap names
// inside the body. ok is false if the answer was cut, is not JSON, or has another shape.
func records(ans Answer, wrap []string) ([]any, bool) {
	if ans.Cut {
		return nil, false
	}
	var v any
	if json.Unmarshal([]byte(ans.Body), &v) != nil {
		return nil, false
	}
	for _, f := range wrap {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		v = m[f]
	}
	items, ok := v.([]any)
	return items, ok
}

// holds reports whether a field of rec is one of the values sent, as a query string spells
// them. A list field holds a value if the list contains one of them.
func holds(rec any, field string, values []string) bool {
	m, ok := rec.(map[string]any)
	if !ok {
		return false
	}
	have := []any{m[field]}
	if list, isList := m[field].([]any); isList {
		have = list
	}
	for _, h := range have {
		for _, v := range values {
			for one := range strings.SplitSeq(v, ",") {
				if spelt(h) == one {
					return true
				}
			}
		}
	}
	return false
}

func spelt(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case nil:
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// sorted reports whether items are in the order that the sort value by asks for. The order is
// ascending by its field, or descending if the value starts with '-'.
func sorted(items []any, by string) bool {
	field, desc := strings.TrimPrefix(by, "-"), strings.HasPrefix(by, "-")
	for i := 1; i < len(items); i++ {
		a, aok := items[i-1].(map[string]any)
		b, bok := items[i].(map[string]any)
		if !aok || !bok {
			return false
		}
		c := compare(a[field], b[field])
		if desc && c < 0 || !desc && c > 0 {
			return false
		}
	}
	return true
}

func compare(a, b any) int {
	if x, ok := a.(float64); ok {
		if y, ok := b.(float64); ok {
			return cmp.Compare(x, y)
		}
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}
