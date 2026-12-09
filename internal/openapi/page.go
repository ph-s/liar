package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// pagePlan describes how a list pages its records. It uses the query parameters that the
// spec declares for the list. It finds them by name, because the parameters of a page
// are only ever recognized by their names. It is the value passed to
// api.page(rows, req, p). It also holds what the response says about the page: the
// total, has-more, next and previous fields of the wrapper, and the X-Total-Count and
// Link headers.
type pagePlan struct {
	style  string // offset, page, cursor (by the key of a record) or token (an opaque offset); "" pages nothing
	size   string // the page size parameter, or ""
	dflt   int    // the size when the request sends none; 0 is every record
	offset string
	page   string
	base   int // the first page's number: 0 or 1
	after  string
	before string
	token  string
	// unread lists the query parameters that have a name like a page parameter and that
	// liar does not read. The list answers every record, and the report says so.
	unread []string
}

// These are the names that each part of a page goes by. Names are compared in lower case
// with '-' and '_' removed.
var (
	sizeNames   = []string{"limit", "perpage", "pagesize", "size", "maxresults", "first", "count"}
	offsetNames = []string{"offset", "skip", "start", "startindex"}
	pageNames   = []string{"page", "pagenumber", "pagenum", "pageindex"}
	afterNames  = []string{"startingafter", "after"}
	beforeNames = []string{"endingbefore", "before"}
	tokenNames  = []string{"cursor", "pagetoken", "nextpagetoken", "continuationtoken", "continue", "nexttoken", "marker", "pagecursor"}
)

// pagingWord reports whether the name of a query parameter looks like a paging parameter.
// This lets liar report a parameter it does not read, instead of silently answering with
// every record.
func pagingWord(name string) bool {
	n := normName(name)
	for _, w := range []string{"page", "cursor", "token", "offset", "limit", "after", "before", "skip", "marker", "since", "continu"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

func normName(s string) string {
	return strings.ToLower(separators.Replace(s))
}

// planPage reads the query parameters of a list and returns the page that they ask for.
// It also returns used, the set of parameters that it reads, so that they are not also
// taken for filters.
func (a *analyzer) planPage(params []map[string]any) (*pagePlan, map[string]bool) {
	byNorm := map[string]map[string]any{}
	var names []string
	for _, prm := range params {
		if str(prm["in"]) != "query" {
			continue
		}
		name := str(prm["name"])
		names = append(names, name)
		if _, ok := byNorm[normName(name)]; !ok {
			byNorm[normName(name)] = prm
		}
	}
	find := func(cands []string) (string, map[string]any) {
		for _, c := range cands {
			if prm, ok := byNorm[c]; ok {
				return str(prm["name"]), prm
			}
		}
		return "", nil
	}
	p := &pagePlan{}
	used := map[string]bool{}
	var sizePrm map[string]any
	p.size, sizePrm = find(sizeNames)
	p.token, _ = find(tokenNames)
	p.after, _ = find(afterNames)
	p.before, _ = find(beforeNames)
	var pagePrm map[string]any
	p.page, pagePrm = find(pageNames)
	p.offset, _ = find(offsetNames)
	switch {
	case p.token != "":
		p.style, p.after, p.before, p.page, p.offset = "token", "", "", "", ""
	case p.after != "" || p.before != "":
		p.style, p.page, p.offset = "cursor", "", ""
	case p.page != "":
		p.style, p.offset = "page", ""
		p.base = a.firstPage(pagePrm)
	case p.offset != "" || p.size != "":
		p.style = "offset"
	}
	p.dflt = a.defaultSize(sizePrm)
	for _, n := range []string{p.size, p.offset, p.page, p.after, p.before, p.token} {
		if n != "" {
			used[n] = true
		}
	}
	p.unread = unreadPaging(names, used)
	if p.style == "" && len(p.unread) == 0 {
		return nil, used
	}
	return p, used
}

// firstPage returns the number of the first page for the page parameter prm. It is 0 if
// the minimum or the default in its schema is 0, and 1 otherwise.
func (a *analyzer) firstPage(prm map[string]any) int {
	ps := obj(a.resolved(prm["schema"]))
	if n, ok := number(ps["minimum"]); ok && n == 0 {
		return 0
	}
	if n, ok := number(ps["default"]); ok && n == 0 {
		return 0
	}
	return 1
}

// defaultSize returns the page size for a request that sends none. It is the default of
// the size parameter prm if that is a positive whole number. Otherwise it is 0, which
// means every record. The argument prm is nil if there is no size parameter.
func (a *analyzer) defaultSize(prm map[string]any) int {
	if prm == nil {
		return 0
	}
	if n, ok := number(obj(a.resolved(prm["schema"]))["default"]); ok && n > 0 && n == float64(int(n)) {
		return int(n)
	}
	return 0
}

// unreadPaging returns the sorted query parameters in names that look like paging
// parameters but are not in used. This means the page does not read them.
func unreadPaging(names []string, used map[string]bool) []string {
	var out []string
	for _, n := range names {
		if !used[n] && pagingWord(n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// describe returns the clause that the report uses to say how a list pages, or "" if p is
// nil.
func (p *pagePlan) describe() string {
	if p == nil {
		return ""
	}
	var parts []string
	q := func(names ...string) string {
		var out []string
		for _, n := range names {
			if n != "" {
				out = append(out, n)
			}
		}
		return strings.Join(out, " and ")
	}
	switch p.style {
	case "offset":
		parts = append(parts, "pages by "+q(p.size, p.offset))
	case "page":
		parts = append(parts, fmt.Sprintf("pages by %s (from %d)", q(p.page, p.size), p.base))
	case "cursor":
		parts = append(parts, "pages by the key in "+q(p.after, p.before)+sizeSuffix(p.size))
	case "token":
		parts = append(parts, "pages by the token in "+p.token+sizeSuffix(p.size))
	}
	if len(p.unread) > 0 {
		parts = append(parts, fmt.Sprintf("does not read %s, so it answers every record", strings.Join(p.unread, ", ")))
	}
	return strings.Join(parts, "; ")
}

func sizeSuffix(size string) string {
	if size == "" {
		return ""
	}
	return " and " + size
}

// arg returns the object that api.page takes for p.
func (p *pagePlan) arg(key string) map[string]any {
	// An empty style pages nothing, and api.page calls that style none.
	out := map[string]any{"style": cmp.Or(p.style, "none")}
	set := func(k, v string) {
		if v != "" {
			out[k] = v
		}
	}
	set("size", p.size)
	set("offset", p.offset)
	set("page", p.page)
	set("after", p.after)
	set("before", p.before)
	set("token", p.token)
	if p.style == "page" {
		out["base"] = float64(p.base)
	}
	// A spec that names no default size answers every record. api.page
	// defaults to a size of 20, which would not do that.
	if p.style != "" {
		out["default"] = nil
	}
	if p.dflt > 0 {
		out["default"] = float64(p.dflt)
	}
	if p.style == "cursor" {
		out["key"] = key
	}
	return out
}

// metaField is a field of the wrapper of a list that says something about the page. It
// also holds the Jsonnet that computes the field from `page`, which is the answer of
// api.page.
type metaField struct {
	path []string // the field, at the wrapper's top or one object down (meta.total)
	code string
	// nullable is true if the field may be null when it has nothing to say, such as next
	// on the last page. Otherwise the field is left out of the response.
	nullable bool
	optional bool // the field may be null or absent, so it can say "none"
}

// metaNames lists the fields of a wrapper that the mock fills in. Each entry is a kind
// of field, with the names that it goes by.
var metaNames = []struct {
	names []string
	types []string
	code  string
	maybe bool // has nothing to say on some page: a next link on the last one
}{
	{[]string{"total", "totalcount", "count", "totalitems", "totalresults", "totalrecords", "totalelements", "totalsize"}, []string{"integer", "number"}, "page.total", false},
	{[]string{"hasmore", "hasnext", "hasnextpage", "more"}, []string{"boolean"}, "page.hasMore", false},
	{[]string{"next", "nexturl", "nextpage", "nextlink"}, []string{"string"}, "api.link(req, page.next)", true},
	{[]string{"previous", "prev", "previousurl", "prevurl", "previouspage", "prevpage", "previouslink", "prevlink"}, []string{"string"}, "api.link(req, page.prev)", true},
	{[]string{"nextcursor", "nextpagetoken", "nexttoken", "endcursor"}, []string{"string"}, "page.nextToken", true},
	{[]string{"prevcursor", "previouscursor", "prevpagetoken", "previouspagetoken", "starttoken", "startcursor"}, []string{"string"}, "page.prevToken", true},
}

// metaFields returns the fields of the wrapper of a list that say something about the
// page. They are at the top of the wrapper, or inside one object that is named for page
// metadata, such as meta, links or pagination. A number with a name like one of the
// parameters of page echoes what the page is, and is not a random draw. Examples are
// limit and offset, or page and size. A name that metaNames already reads keeps that
// meaning, because count is as often a size parameter as the total of a wrapper.
func (a *analyzer) metaFields(wrapper any, wrap []string, page *pagePlan) []metaField {
	echoes := pageEchoes(page)
	var out []metaField
	var scan func(s any, at []string, depth int)
	scan = func(s any, at []string, depth int) {
		sm := obj(a.resolved(s))
		props := a.properties(s)
		required := map[string]bool{}
		for _, r := range asList(sm["required"]) {
			required[str(r)] = true
		}
		for _, name := range slices.Sorted(maps.Keys(props)) {
			if len(at) == 0 && len(wrap) > 0 && name == wrap[0] {
				continue
			}
			ps := obj(a.resolved(props[name]))
			n := normName(name)
			if depth == 0 && schemaType(ps) == "object" && slices.Contains([]string{"meta", "links", "pagination", "paging", "pageinfo", "page"}, n) {
				scan(props[name], []string{name}, 1)
				continue
			}
			named := namedMeta(at, name, ps, required[name])
			out = append(out, named...)
			if code, ok := echoes[n]; ok && len(named) == 0 && slices.Contains([]string{"integer", "number"}, schemaType(ps)) {
				out = append(out, metaField{path: append(slices.Clip(at), name), code: code})
			}
		}
	}
	scan(wrapper, nil, 0)
	return out
}

// pageEchoes returns the codes that answer what the page is. The map is keyed by the
// normName of the parameter that asks for each one. It returns nil if the list does not page.
func pageEchoes(page *pagePlan) map[string]string {
	if page == nil {
		return nil
	}
	echoes := map[string]string{}
	for param, code := range map[string]string{page.size: "page.size", page.offset: "page.offset", page.page: "page.page"} {
		if param != "" {
			echoes[normName(param)] = code
		}
	}
	return echoes
}

// namedMeta reads the field name, inside the object at at, as metaNames does. It returns
// a metaField for each entry that names the field with the type of ps, and none if no
// entry does. The argument required is true if the object requires the field.
func namedMeta(at []string, name string, ps map[string]any, required bool) []metaField {
	n := normName(name)
	var out []metaField
	for _, mn := range metaNames {
		if !slices.Contains(mn.names, n) || !slices.Contains(mn.types, schemaType(ps)) {
			continue
		}
		out = append(out, metaField{
			path:     append(slices.Clip(at), name),
			code:     mn.code,
			nullable: mn.maybe && nullable(ps),
			optional: mn.maybe && !required,
		})
	}
	return out
}

// nullable reports whether schema s allows null. It does if it has a 3.1 type list with
// "null", or the nullable keyword of 3.0.
func nullable(s map[string]any) bool {
	if s["nullable"] == true {
		return true
	}
	for _, t := range asList(s["type"]) {
		if t == "null" {
			return true
		}
	}
	return false
}

// pageHeader returns the Jsonnet that computes the value of a response header from page,
// if the header says something about the page. It returns "" for any other header.
func pageHeader(name string) string {
	switch strings.ToLower(name) {
	case "x-total-count":
		return "std.toString(page.total)"
	case "link":
		return "api.linkHeader(req, page)"
	}
	return ""
}
