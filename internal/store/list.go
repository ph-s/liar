package store

import (
	"bytes"
	"encoding/json"
	"slices"
)

// matches reports whether the record's field holds one of values. If the field
// is a list, it reports whether one of the list's items does. An item that is
// an object matches if any of its fields holds one of values, ignoring fields
// that hold an object or a list. A record that is not an object, or that has no
// such field, never matches. This is the liar/api filter, written in Go.
func matches(rec any, field string, values []any) bool {
	obj, ok := rec.(map[string]any)
	if !ok {
		return false
	}
	v, ok := obj[field]
	if !ok {
		return false
	}
	if list, ok := v.([]any); ok {
		return slices.ContainsFunc(list, func(item any) bool { return itemMatches(item, values) })
	}
	return scalarIn(v, values)
}

func itemMatches(item any, values []any) bool {
	if fields, ok := item.(map[string]any); ok {
		for _, f := range fields {
			if scalarIn(f, values) {
				return true
			}
		}
		return false
	}
	return scalarIn(item, values)
}

// scalarIn reports whether v is one of values. The values never hold a map or a
// slice, so a map or slice v can never match. The switch returns early for
// them because comparing one with == would panic.
func scalarIn(v any, values []any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return false
	}
	return slices.Contains(values, v)
}

// List returns a page of the collection's records, in key order (see Rows).
// It keeps the records whose field holds one of values, or every record if
// field is "". The page starts at offset and holds at most limit records. The
// values are strings, float64s and bools. The caller decides how to read a
// query value (see the readings in eval).
//
// A negative offset starts at the first record. An offset past the end gives an
// empty page. A negative limit returns every record from the offset on. These
// are the liar/api page rules.
//
// List filters and counts the records in Go, where they already are, and hands
// only the page to Jsonnet. Converting every record to Jsonnet values was most
// of the cost of a request. total is the number of records that matched, before
// the page was cut. ok is false if the collection does not exist.
func (s *Snapshot) List(name, field string, values []any, offset, limit int) (total int, items []any, ok bool) {
	rows, ok := s.Rows(name)
	if !ok {
		return 0, nil, false
	}
	if field != "" {
		kept := make([]any, 0, len(rows))
		for _, r := range rows {
			if matches(r, field, values) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	total = len(rows)
	lo := max(0, min(offset, total))
	hi := total
	if limit >= 0 {
		hi = min(lo+limit, total)
	}
	return total, rows[lo:hi], true
}

// MarshalJSON encodes the data the way `store::` declares it, collection → key
// → record. Collections come by name and each one's records come in key order
// (see Rows). The same data therefore always encodes to the same bytes, in the
// order that a list answers.
func (s *Snapshot) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, name := range s.names {
		if i > 0 {
			b.WriteByte(',')
		}
		writeKey(&b, name)
		b.WriteByte('{')
		c := s.colls[name]
		c.derive()
		for j, k := range c.order {
			if j > 0 {
				b.WriteByte(',')
			}
			writeKey(&b, k)
			rec, err := json.Marshal(c.recs[k])
			if err != nil {
				return nil, err
			}
			b.Write(rec)
		}
		b.WriteByte('}')
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func writeKey(b *bytes.Buffer, k string) {
	enc, _ := json.Marshal(k) // a string always encodes
	b.Write(enc)
	b.WriteByte(':')
}
