package coverage

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ph-s/liar/internal/openapi"
)

// readRecords returns the records of each data/ file that a variation or a relation names,
// keyed by file. It also returns the reason for each file that could not be read.
func readRecords(dir string, elements []openapi.Element) (map[string][]any, []string) {
	out := map[string][]any{}
	var problems []string
	for _, el := range elements {
		if el.Kind != openapi.KindVariation && el.Kind != openapi.KindRelation {
			continue
		}
		if _, done := out[el.File]; done {
			continue
		}
		var recs []any
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(el.File)))
		if err == nil {
			err = json.Unmarshal(b, &recs)
		}
		if err != nil {
			problems = append(problems, el.File+": "+err.Error())
		}
		out[el.File] = recs
	}
	return out, problems
}

// routeText returns the text of the routes and the libraries, where a webhook's function is
// called. It leaves out lib/webhooks.libsonnet, which declares the webhooks.
func routeText(dir string) string {
	var b strings.Builder
	for _, glob := range []string{"liar.jsonnet", "routes/*sonnet", "lib/*sonnet"} {
		paths, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(glob)))
		for _, p := range paths {
			if filepath.Base(p) != "webhooks.libsonnet" {
				t, _ := os.ReadFile(p)
				b.Write(t)
			}
		}
	}
	return b.String()
}

// recordShows reports whether rec, a record of el's model, shows el, a variation or a
// relation.
func (ev *evidence) recordShows(el openapi.Element, rec any) bool {
	m, ok := rec.(map[string]any)
	if !ok {
		return false
	}
	v, has := m[el.Field]
	switch {
	case el.Kind == openapi.KindRelation:
		return has && v != nil
	case el.Schema != nil:
		return ev.accepts(el, rec)
	case el.Absent:
		return !has
	case el.Value == nil:
		return has && v == nil
	}
	return has && sameJSON(v, el.Value)
}

// bodyShows reports whether a step's JSON body, or an item in it, shows el, a variation of a
// field. Only a record in data/ shows an alternative, and that record is checked against its
// schema.
func (ev *evidence) bodyShows(el openapi.Element, body []byte) bool {
	if el.Kind != openapi.KindVariation || el.Absent || el.Schema != nil || len(body) == 0 {
		return false
	}
	var v any
	if json.Unmarshal(body, &v) != nil {
		return false
	}
	items, ok := v.([]any)
	if !ok {
		items = []any{v}
	}
	return slices.ContainsFunc(items, func(it any) bool { return ev.recordShows(el, it) })
}

func sameJSON(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}
