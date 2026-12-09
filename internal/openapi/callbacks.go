package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// The callbacks of an operation and the webhooks of a document describe requests that
// the API makes, not answers that it gives. The key of a callback is the URL it goes to.
// It is a runtime expression, read from the request or the response at that time, so the
// route sends the callback with the envelope's send. A webhook has no URL in the spec.
// It is a helper in lib/webhooks.libsonnet, and a route fires it with the URL that the
// route chooses.

// callbackSend is one request that a callback describes, in the form that the route
// that sends it declares.
//
// It has no delay. A spec says when a callback goes in prose, if at all, such as "once
// the job finishes". A delay guessed from nothing would make every test of the mock wait
// for it. The author of the route adds a delay where the order or the wait matters.
type callbackSend struct {
	name    string   // the callback's name, under the operation's callbacks
	key     string   // its runtime expression, as the spec spells it: the URL it goes to
	method  string   // as it is sent
	headers []header // the Content-Type a non-JSON body declares, then each required header
	body    value    // nil where the request has none
}

// CallbackOp is the report entry for one request that the callbacks of an operation
// describe. It says that the route sends the request, or why it does not.
type CallbackOp struct {
	Op     string // the operation it follows: POST /subscriptions
	Name   string // the callback's name
	URL    string // its runtime expression, as the spec spells it
	Method string // the method it is sent with; "" where the whole callback is skipped
	After  string // the response it goes with: the operation's default
	Why    string // why it is not sent; "" for one the route sends
}

func (c CallbackOp) String() string {
	name := c.Name
	if c.Method != "" && c.Why != "" {
		name += " " + c.Method
	}
	if c.Why != "" {
		return fmt.Sprintf("skipped callback %s of %s (%s): %s", name, c.Op, c.URL, c.Why)
	}
	return fmt.Sprintf("callback %s of %s: %s %s, sent after its %s", c.Name, c.Op, c.Method, c.URL, c.After)
}

// WebhookOp is the report entry for one operation of the webhooks in the spec. It names
// the helper that lib/webhooks.libsonnet has for the operation, or says why there is none.
type WebhookOp struct {
	Name   string // as the spec's webhooks names it
	Method string
	Helper string // its member of lib/webhooks.libsonnet; "" where it is skipped
	Why    string
}

func (w WebhookOp) String() string {
	if w.Why != "" {
		return fmt.Sprintf("skipped webhook %s %s: %s", w.Name, w.Method, w.Why)
	}
	return fmt.Sprintf("webhook %s: %s from lib/webhooks.libsonnet, sent by the route that should fire it with send: [webhooks%s(url)]", w.Name, w.Method, fieldAccess(w.Helper))
}

// webhookHelper is one function of lib/webhooks.libsonnet. It sends the request that a
// webhook describes to the URL that it is given.
type webhookHelper struct {
	name    string // its member name
	summary string
	send    callbackSend
	mark    string
}

// webhooksFile holds the content of lib/webhooks.libsonnet and the values that it binds.
type webhooksFile struct {
	helpers []webhookHelper
	uses    uses
}

// callbacks returns the requests that the callbacks of op describe. The route at sends
// them after the default response of o. They are sorted by callback name, then key, then
// method. The report lists each skipped callback. A warning also names each expression
// that liar does not read.
func (a *analyzer) callbacks(at opAt, op map[string]any, o *operation) ([]callbackSend, error) {
	declared := obj(op["callbacks"])
	var out []callbackSend
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if isData(name) {
			continue
		}
		cb, err := a.spec.deref(declared[name])
		if err != nil {
			return nil, fmt.Errorf("callbacks.%s: %w", name, err)
		}
		for _, key := range slices.Sorted(maps.Keys(cb)) {
			if isData(key) {
				continue
			}
			sends, err := a.callback(at, o, name, key, cb[key])
			if err != nil {
				return nil, fmt.Errorf("callbacks.%s: %w", name, err)
			}
			out = append(out, sends...)
		}
	}
	return out, nil
}

// callback returns the requests of the path item raw of the callback name. Each request
// is sent to key, and there is one for each method of the item.
func (a *analyzer) callback(at opAt, o *operation, name, key string, raw any) ([]callbackSend, error) {
	item, err := a.spec.deref(raw)
	if err != nil {
		return nil, err
	}
	line := CallbackOp{Op: at.op(), Name: name, URL: key, After: o.defaultKey}
	if bad := unreadExpression(key); bad != "" {
		line.Why = "it uses " + bad + ", which liar does not read"
		a.warn(Warning{
			Pointer: opPointer(at.path, at.method, "callbacks", name, key),
			Op:      at.op(),
			Msg:     fmt.Sprintf("callback %s skipped: %s uses %s, which liar does not read", name, key, bad),
		})
		a.callbackOps = append(a.callbackOps, line)
		return nil, nil
	}
	methods, skipped := declaredMethods(item)
	for _, s := range skipped {
		l := line
		l.Method, l.Why = s.method, s.why
		a.callbackOps = append(a.callbackOps, l)
	}
	slices.SortFunc(methods, func(x, y string) int { return strings.Compare(sentAs(x), sentAs(y)) })
	var out []callbackSend
	for _, method := range methods {
		l := line
		l.Method = sentAs(method)
		send, why, err := a.sentRequest(at, item, pathEntry{item: item}.op(method))
		if err != nil {
			return nil, err
		}
		if why == "" && !o.answersSuccess() {
			// A callback goes with a success, as a write is made with one. An operation
			// whose default is not a success would never send it.
			why = "the operation answers no success by default, and a callback goes with one"
		}
		if l.Why = why; why == "" {
			send.name, send.key, send.method = name, key, l.Method
			out = append(out, send)
		}
		a.callbackOps = append(a.callbackOps, l)
	}
	return out, nil
}

// answersSuccess reports whether the default response of o is a 2xx. Its callbacks go
// only then.
func (o *operation) answersSuccess() bool {
	for _, r := range o.responses {
		if r.key == o.defaultKey {
			return r.status >= 200 && r.status < 300
		}
	}
	return false
}

// sentRequest returns the request that op describes. The operation op belongs to the path
// item of a callback or a webhook. The caller sets the method. The body is drawn from the
// request body of op, as a response body is drawn, and examples come first. Each required
// header has its example or a drawn value. The result why says why the request cannot
// be sent.
func (a *analyzer) sentRequest(at opAt, item, op map[string]any) (out callbackSend, why string, err error) {
	rb, err := a.spec.deref(op["requestBody"])
	if err != nil {
		return out, "", fmt.Errorf("requestBody: %w", err)
	}
	if content := obj(rb["content"]); len(content) > 0 {
		mt, media, _ := pickMedia(content)
		if _, ok := media["itemSchema"]; ok {
			if _, ok := media["schema"]; !ok {
				return out, fmt.Sprintf("its request body (%s) is only an itemSchema, a stream, and a request liar sends has none", mt), nil
			}
			// A schema beside the itemSchema describes the whole body, and that is what the request sends.
			media = withoutKey(media, "itemSchema")
		}
		drawn := a.response(at, responseInfo{key: "200", status: 200, resp: map[string]any{"content": map[string]any{mt: media}}}, nil, nil)
		out.headers = drawn.headers
		if lit, isLit := drawn.body.(litValue); drawn.shape == shapeBody && (!isLit || lit.v != nil) {
			out.body = drawn.body
		}
	}
	params, err := a.parameters(item, op)
	if err != nil {
		return out, "", err
	}
	slices.SortFunc(params, func(x, y map[string]any) int { return cmp.Compare(str(x["name"]), str(y["name"])) })
	for i, prm := range params {
		name := str(prm["name"])
		// OpenAPI says a header parameter named Content-Type is ignored, because the
		// media type of the body sets that header.
		if str(prm["in"]) != "header" || prm["required"] != true || http.CanonicalHeaderKey(name) == "Content-Type" {
			continue
		}
		out.headers = append(out.headers, header{name, a.headerValue(prm, name, routeSeed.derive(i+1))})
	}
	return out, "", nil
}

// queryRead returns the query parameters that the URLs of sends name, and the headers
// that they name, as "header <Name>". A route reads these by sending them.
func queryRead(sends []callbackSend) map[string]bool {
	out := map[string]bool{}
	for _, s := range sends {
		for _, e := range expressions(s.key) {
			if name, ok := strings.CutPrefix(e, "$request.query."); ok {
				out[name] = true
			}
			if name, ok := strings.CutPrefix(e, "$request.header."); ok {
				out["header "+http.CanonicalHeaderKey(name)] = true
			}
		}
	}
	return out
}

// expressions returns the runtime expressions in key, a callback key that
// unreadExpression accepts.
func expressions(key string) []string {
	if strings.HasPrefix(key, "$") {
		return []string{key}
	}
	var out []string
	for _, piece := range strings.Split(key, "{")[1:] {
		out = append(out, piece[:strings.IndexByte(piece, '}')])
	}
	return out
}

// unreadExpression returns the first runtime expression in key, a callback key, that
// liar does not read. It returns "" if liar reads every expression. The key is one
// expression, or a string with expressions in braces. If a brace does not close, the
// whole key is returned.
func unreadExpression(key string) string {
	if strings.HasPrefix(key, "$") {
		if readsExpression(key) {
			return ""
		}
		return key
	}
	rest := key
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			if strings.Contains(rest, "}") {
				return key
			}
			return ""
		}
		if strings.Contains(rest[:open], "}") {
			return key
		}
		end := strings.IndexByte(rest[open:], '}')
		if end < 0 {
			return key
		}
		e := rest[open+1 : open+end]
		if !readsExpression(e) {
			return e
		}
		rest = rest[open+end+1:]
	}
}

// readsExpression reports whether e is a runtime expression that a generated route reads.
// These are:
//   - $url and $method.
//   - A path, query or header parameter of the request, by name.
//   - A pointer into the request body.
//   - A header, or a pointer into the body, of the response that the route answers.
//
// $statusCode is not read, because a callback goes with a success and no URL has been
// seen to name the status. A whole body is not read either, because it is not a URL.
func readsExpression(e string) bool {
	switch e {
	case "$url", "$method":
		return true
	}
	for _, prefix := range []string{"$request.path.", "$request.query.", "$request.header.", "$response.header."} {
		if name, ok := strings.CutPrefix(e, prefix); ok {
			return name != "" && !strings.ContainsAny(name, "{}")
		}
	}
	for _, prefix := range []string{"$request.body#", "$response.body#"} {
		if ptr, ok := strings.CutPrefix(e, prefix); ok {
			return (ptr == "" || strings.HasPrefix(ptr, "/")) && !strings.ContainsAny(ptr, "{}") && !slices.ContainsFunc(pointerTokens(ptr), isIndex)
		}
	}
	return false
}

// isIndex reports whether a token of a pointer may be the index of an array. The route
// reads a pointer through objects only, which takes one line of Jsonnet. Reading through
// a list as well would need a function of its own. So a callback whose URL needs an index
// is skipped, as one that uses an expression liar does not read.
func isIndex(token string) bool {
	return token != "" && strings.Trim(token, "0123456789") == ""
}

// webhooks returns the helpers in lib/webhooks.libsonnet. There is one helper for each
// operation of the webhooks in the spec, sorted by name, then method. A webhook with one
// operation gets a helper with its own name. A webhook with several operations gets one
// helper per method, named from the webhook and the method. A helper that took the method
// as an argument would ask the route for what the spec already says.
func (a *analyzer) webhooks() (*webhooksFile, error) {
	declared := obj(a.spec.root["webhooks"])
	f := &webhooksFile{uses: newUses()}
	names := newNamer(false)
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if isData(name) {
			continue
		}
		if err := a.webhook(f, names, name, declared[name]); err != nil {
			return nil, fmt.Errorf("webhooks.%s: %w", name, err)
		}
	}
	if len(f.helpers) == 0 {
		return nil, nil
	}
	return f, nil
}

// webhook adds to f a helper for each operation in the path item raw of the webhook name.
func (a *analyzer) webhook(f *webhooksFile, names *namer, name string, raw any) error {
	item, err := a.spec.deref(raw)
	if err != nil {
		return err
	}
	methods, skipped := declaredMethods(item)
	for _, s := range skipped {
		a.webhookOps = append(a.webhookOps, WebhookOp{Name: name, Method: s.method, Why: s.why})
	}
	slices.SortFunc(methods, func(x, y string) int { return strings.Compare(sentAs(x), sentAs(y)) })
	for _, method := range methods {
		op := pathEntry{item: item}.op(method)
		line := WebhookOp{Name: name, Method: sentAs(method)}
		send, why, err := a.sentRequest(opAt{name, method}, item, op)
		if err != nil {
			return err
		}
		if why != "" {
			line.Why = why
			a.webhookOps = append(a.webhookOps, line)
			continue
		}
		helper := name
		if len(methods) > 1 {
			helper += "_" + sentAs(method)
		}
		line.Helper = names.unique(helper)
		send.method = sentAs(method)
		f.helpers = append(f.helpers, webhookHelper{
			name:    line.Helper,
			summary: oneLine(str(op["summary"])),
			send:    send,
			mark:    fmt.Sprintf("in the route that fires this, add send: [webhooks%s(url)].", fieldAccess(line.Helper)),
		})
		if send.body != nil {
			f.uses.add(send.body)
		}
		for _, hd := range send.headers {
			f.uses.add(hd.v)
		}
		a.webhookOps = append(a.webhookOps, line)
	}
	return nil
}
