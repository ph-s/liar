package router

import (
	"strings"
	"testing"
)

// FuzzParsePattern checks that ParsePattern keeps its promise for any key that
// a router file could hold. It must return. It must give either an error or a
// pattern that spells back exactly the key it was given.
func FuzzParsePattern(f *testing.F) {
	for _, seed := range []string{
		"/", "/health", "/users/{id}", "/files/{path...}", "/{rest...}", "/a/{b}/c/{d...}",
		"users/{id}", "/a//b", "/users/", "/a/{}", "/a/{1x}", "/a/{x", "/a/x}", "/a/{x}{y}",
		"/{id}/{id}", "/{a...}/b", "/{a...}...", "/{a.b}", "/é/{ü}", "", "//", "/ ", "/{ }",
		"/u/:id", "/f/*", "/a/{x...}/{y...}", "/a/{_}", "/{A_1}",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		p, err := ParsePattern(raw)
		if err != nil {
			if p.Raw != "" || p.Segments != nil {
				t.Fatalf("ParsePattern(%q) = %+v with an error %v", raw, p, err)
			}
			return
		}
		if p.Raw != raw {
			t.Fatalf("ParsePattern(%q).Raw = %q", raw, p.Raw)
		}
		var spelt strings.Builder
		names := map[string]bool{}
		for i, s := range p.Segments {
			spelt.WriteString("/")
			switch s.Kind {
			case KindLiteral:
				if s.Name == "" || strings.ContainsAny(s.Name, "/{}") {
					t.Fatalf("ParsePattern(%q): literal segment %q", raw, s.Name)
				}
				spelt.WriteString(s.Name)
			case KindParam, KindWildcard:
				if !paramRe.MatchString("{"+s.Name+"}") || names[s.Name] {
					t.Fatalf("ParsePattern(%q): parameter name %q is malformed or repeated", raw, s.Name)
				}
				names[s.Name] = true
				if s.Kind == KindWildcard {
					if i != len(p.Segments)-1 {
						t.Fatalf("ParsePattern(%q): wildcard %q is not the last segment", raw, s.Name)
					}
					spelt.WriteString("{" + s.Name + "...}")
				} else {
					spelt.WriteString("{" + s.Name + "}")
				}
			default:
				t.Fatalf("ParsePattern(%q): segment kind %d", raw, s.Kind)
			}
		}
		want := spelt.String()
		if want == "" {
			want = "/"
		}
		if want != raw {
			t.Fatalf("ParsePattern(%q) spells back as %q", raw, want)
		}
	})
}
