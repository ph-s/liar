package eval

import (
	"context"
	"fmt"
)

// RouteEntry describes one entry of the route table: a pattern key from the
// router object, and the shape of its value. Methods is set only when Type is
// "object". Walking std.objectFields never forces the method values themselves.
// So RouteTable succeeds even when every handler would fail if called.
type RouteEntry struct {
	Pattern string   `json:"pattern"`
	Type    string   `json:"type"`
	Methods []string `json:"methods"`
}

type routeTableResult struct {
	Type   string       `json:"type"`
	Routes []RouteEntry `json:"routes"`
}

// RouteTable extracts the route table from the router file without forcing any
// route value. A route value that would raise if called, or even if forced,
// still appears here. RouteTable uses only std.objectFields, which lists field
// names without evaluating them.
//
// ctx bounds the load as it bounds a route. The router's top level is the
// author's code, so a loop there never finishes on its own. If ctx stops the
// load, RouteTable returns ctx's own error, not Jsonnet's.
func (v *VM) RouteTable(ctx context.Context) ([]RouteEntry, error) {
	snippet := fmt.Sprintf(`
local router = import %s;
local t = std.type(router);
{
  type: t,
  routes: if t == 'object' then [
    {
      pattern: p,
      type: std.type(router[p]),
      methods: if std.isObject(router[p]) then std.objectFields(router[p]) else [],
    }
    for p in std.objectFields(router)
  ] else [],
}
`, jsonString(v.path))

	var result routeTableResult
	if err := v.evalSnippet(ctx, "<liar:routes>", snippet, "route table", &result); err != nil {
		return nil, err
	}
	if result.Type != "object" {
		return nil, fmt.Errorf("router must evaluate to an object, got %s", result.Type)
	}
	return result.Routes, nil
}

// StaticProxy reports whether router[pattern][method] is an object with a proxy
// field, not a function. Such a route forwards whatever it is sent, and says so
// without being given the request. The server streams the body of such a route
// to the upstream instead of reading it first. Nothing in the route can look at
// the body.
//
// StaticProxy forces the handler but not its fields. A proxy field that fails
// is the route's own error, and is found when the route is evaluated.
func (v *VM) StaticProxy(ctx context.Context, pattern, method string) (bool, error) {
	snippet := fmt.Sprintf(`
local handler = (import %s)[%s][%s];
std.isObject(handler) && std.objectHas(handler, 'proxy')
`, jsonString(v.path), jsonString(pattern), jsonString(method))
	var static bool
	if err := v.evalSnippet(ctx, "<liar:proxy>", snippet, "proxy check", &static); err != nil {
		return false, err
	}
	return static, nil
}

// HiddenFields lists the router's hidden top-level fields, such as `store::`
// and `checks::`, without forcing any of them. std.objectFieldsAll lists names
// only. A router that is not an object has none, and RouteTable reports that.
func (v *VM) HiddenFields(ctx context.Context) ([]string, error) {
	snippet := fmt.Sprintf(`
local router = import %s;
if std.isObject(router) then std.setDiff(std.objectFieldsAll(router), std.objectFields(router)) else []
`, jsonString(v.path))
	var names []string
	if err := v.evalSnippet(ctx, "<liar:hidden>", snippet, "hidden fields", &names); err != nil {
		return nil, err
	}
	return names, nil
}
