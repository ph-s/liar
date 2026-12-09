package openapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

type responseShape int

const (
	shapeBody  responseShape = iota // { status, headers, body }
	shapeEmpty                      // http.empty(status, headers): no content declared
	shapeError                      // errors.at(status[, message]): the spec's shared error shape
)

type response struct {
	key     string // as the spec declares it, a range as its x00, or default
	status  int
	shape   responseShape
	headers []header // Content-Type first, where it is not application/json, then as declared
	body    value
	message string // what errors.at() is handed, where it sets the error shape's message
	// stream holds the chunks of a response whose media type gives an itemSchema. It is
	// the envelope's stream field, and it replaces body.
	stream []value
}

// header is a response header and its value. The value is always a string.
type header struct {
	name string
	v    value
}

type responseInfo struct {
	key    string
	code   string // as the spec spells it, for a warning's pointer
	status int
	resp   map[string]any
}

// opResponses holds the responses of an operation as liar serves them.
type opResponses struct {
	list    []responseInfo  // sorted by key
	has     map[string]bool // each key the spec declares, a range as its x00, or default
	dflt    string          // the key it answers with when nothing asks for another
	skipped []string        // the codes liar cannot serve
}

// firstOther returns the key of the first 2xx response that the operation declares other
// than not. If there is none, it returns not.
func (rs opResponses) firstOther(not string) string {
	for _, r := range rs.list {
		if r.key != not && r.status >= 200 && r.status < 300 {
			return r.key
		}
	}
	return not
}

// declaredResponses returns the responses of an operation as liar serves them. It also
// records which of them the operation answers with.
func (a *analyzer) declaredResponses(op map[string]any) (opResponses, error) {
	rs := opResponses{has: map[string]bool{}}
	rawResponses := obj(op["responses"])
	for _, code := range slices.Sorted(maps.Keys(rawResponses)) {
		resp, err := a.spec.deref(rawResponses[code])
		if err != nil {
			return opResponses{}, fmt.Errorf("responses.%s: %w", code, err)
		}
		k, status := responseKey(code)
		if k != "default" && (status < 200 || status > 599) {
			rs.skipped = append(rs.skipped, code)
			continue
		}
		if rs.has[k] {
			continue
		}
		rs.has[k] = true
		rs.list = append(rs.list, responseInfo{key: k, code: code, status: status, resp: resp})
	}
	slices.SortStableFunc(rs.list, func(x, y responseInfo) int { return strings.Compare(x.key, y.key) })

	rs.dflt = rs.defaultKey()
	if rs.dflt == "" {
		rs.list = []responseInfo{{key: "200", status: 200}}
		rs.dflt = "200"
	}
	for i := range rs.list {
		if rs.list[i].key == "default" {
			rs.list[i].status = 500
			if rs.dflt == "default" {
				rs.list[i].status = 200
			}
		}
	}
	return rs, nil
}

// responseKey returns the key that a response's code is served under, and the status it
// answers with. A range such as 4XX has the key 400. The status for default is 0, because
// it depends on whether the operation answers with that response.
func responseKey(code string) (key string, status int) {
	switch {
	case code == "default":
		return code, 0
	case statusRange.MatchString(code):
		key = string(code[0]) + "00"
		status, _ = strconv.Atoi(key)
		return key, status
	}
	status, _ = strconv.Atoi(code)
	return code, status
}

// defaultKey returns the key of the response that an operation answers with when nothing
// asks for another. It is the first response with a status below 400. If there is none,
// it is default, then the first response. It returns "" if the operation declares none.
func (rs opResponses) defaultKey() string {
	for _, r := range rs.list {
		if r.key != "default" && r.status < 400 {
			return r.key
		}
	}
	if rs.has["default"] {
		return "default"
	}
	if len(rs.list) > 0 {
		return rs.list[0].key
	}
	return ""
}

// invalidKey returns the declared status that answers a body that breaks its schema. It
// is 400, else 422, else the first other 4xx. If none is declared, it is 400 anyway.
func invalidKey(declared map[string]bool) string {
	for _, k := range []string{"400", "422"} {
		if declared[k] {
			return k
		}
	}
	for _, k := range slices.Sorted(maps.Keys(declared)) {
		if strings.HasPrefix(k, "4") {
			return k
		}
	}
	return "400"
}

// response returns one declared response. If echo is set, it is the model from which a
// body of the request's fields is built, and fields holds those fields. The argument at
// names the operation, for a warning.
func (a *analyzer) response(at opAt, r responseInfo, echo *model, fields value) response {
	out := response{key: r.key, status: r.status, shape: shapeBody}
	content := obj(r.resp["content"])
	mt, media, isJSON := pickMedia(content)
	if ct := servedType(mt, isJSON); ct != "" {
		out.headers = append(out.headers, header{"Content-Type", litValue{ct}})
	}
	out.headers = append(out.headers, a.responseHeaders(at, r)...)
	if len(content) == 0 {
		if r.status == 204 || r.status == 205 || r.status == 304 {
			out.body = nullValue
		} else {
			out.shape = shapeEmpty
		}
		return out
	}
	if streamed, ok := a.streamed(at, r, out, mt, media); ok {
		return streamed
	}
	schema := media["schema"]
	d := drawer{a: a}
	if !isJSON {
		out.body = codeValue{"''"}
		if ex, has := exampleOf(a.spec, media, false); has && isString(ex) {
			out.body = litValue{ex}
		} else if schemaType(obj(schema)) == "string" {
			out.body, _ = d.value(schema, routeSeed, "", 0)
		}
		return out
	}
	switch ex, has := exampleOf(a.spec, media, true); {
	case has:
		out.body = a.exampleValue(schema, ex)
	case a.errModel != nil && r.status >= 400 && a.modelOf(schema) == a.errModel:
		out.shape = shapeError
		if a.errFill.message != "" {
			out.message = errorMessage(r.status, str(r.resp["description"]))
		}
	case echo != nil && a.modelOf(schema) == echo:
		out.body = newValue{echo, fields, routeSeed}
	case schema == nil:
		out.body = nullValue
	default:
		out.body, _ = d.value(schema, routeSeed, "", 0)
	}
	return out
}

// streamed returns out changed to answer with a stream, if its media type mt gives an
// itemSchema. The response then has a Content-Type that says how each chunk is written.
// The envelope requires that header of a stream, even for application/json. If the items
// cannot be framed as mt says, it returns false and out answers as if there were no
// itemSchema. The report names the response and gives the reason.
func (a *analyzer) streamed(at opAt, r responseInfo, out response, mt string, media map[string]any) (response, bool) {
	item, ok := media["itemSchema"]
	if !ok {
		return out, false
	}
	chunks, why := a.streamOf(item, mt, r.status)
	if why != "" {
		a.unstreamed = append(a.unstreamed, UnstreamedOp{Op: at.op(), Response: r.key, MediaType: mt, Why: why})
		return out, false
	}
	if len(out.headers) == 0 || out.headers[0].name != "Content-Type" {
		out.headers = append([]header{{"Content-Type", litValue{mt}}}, out.headers...)
	}
	out.stream = chunks
	return out, true
}

// streamItems is the number of items that a streamed response sends. Three items show a
// sequence: a first, a last, and one between them that is neither. More items would make
// the route file longer and its answer slower to read. They would add nothing that a test
// of the framing needs. One item would not tell a stream from a body.
const streamItems = 3

// recordSeparator begins each JSON text of an application/json-seq stream (RFC 7464).
const recordSeparator = "\x1e"

// streamOf returns the chunks of a response whose media type mt gives an itemSchema,
// item. Each chunk is drawn from the schema as a body is, and framed as mt says. If the
// response cannot be streamed, streamOf returns the reason instead. The framing depends
// on the media type:
//   - text/event-stream: item is the whole event, as OpenAPI 3.2 defines it for this
//     type. The fields of the event are the fields of the chunk (see event).
//   - application/jsonl, application/x-ndjson and application/ndjson: each item is a line
//     of JSON.
//   - application/json-seq and any +json-seq type: each item is a record separator, the
//     item as JSON, and a newline, as RFC 7464 frames a JSON text sequence.
//   - multipart/mixed and any other multipart type: not streamed. Each item is a part
//     with its own headers and boundary, and a chunk of the envelope's stream cannot
//     write these.
//   - any other type: each item is text, written as it is after the previous item. It is
//     streamed only if an item draws as a string. Written as JSON, the item would have a
//     framing that the type does not say.
//
// A status that has no body has no stream. A range such as */* names no one type to frame
// an item by.
func (a *analyzer) streamOf(item any, mt string, status int) ([]value, string) {
	base := mediaBase(mt)
	switch {
	case status == 204 || status == 205 || status == 304:
		return nil, fmt.Sprintf("status %d has no body", status)
	case strings.Contains(mt, "*"):
		return nil, mt + " is a range, which names no one type to frame its items by"
	case strings.HasPrefix(base, "multipart/"):
		return nil, "each item of " + base + " is a part with headers of its own, which a stream does not write"
	}
	lines := slices.Contains([]string{"application/jsonl", "application/x-ndjson", "application/ndjson"}, base)
	seq := base == "application/json-seq" || strings.HasSuffix(base, "+json-seq")
	switch {
	case base == "text/event-stream":
		if a.properties(item)["data"] == nil {
			return nil, "its itemSchema, the whole event under text/event-stream, has no data field"
		}
	case !lines && !seq && !a.drawsString(item):
		return nil, "its items are not strings, and " + base + " is written as text"
	}
	d := drawer{a: a}
	out := make([]value, streamItems)
	for i := range streamItems {
		sd := routeSeed
		if i > 0 {
			sd = routeSeed.derive(i)
		}
		if base == "text/event-stream" {
			out[i] = a.event(item, sd)
			continue
		}
		v, ok := d.value(item, sd, "", 0)
		if !ok {
			v = nullValue
		}
		if seq {
			v = jsonTextValue{v: v, seq: true}
		}
		out[i] = objectValue{[]objectField{{"data", v}}}
	}
	return out, ""
}

// sseFields lists the fields of a server-sent event in the order an event is drawn. A
// chunk of the envelope's stream holds each field under the same name.
var sseFields = []string{"data", "event", "id", "retry"}

// event returns a server-sent event drawn from item, the schema of the whole event. Each
// field is drawn from the schema of the field, merged with the schema of the
// alternative. An alternative exists if item chooses one with oneOf or anyOf, as the
// schema of a body does. Merging draws both the properties that every event has and the
// properties that its kind adds. A field that the event does not have is left out,
// because a chunk holds no other field. A data field given as JSON text has a
// contentMediaType of JSON and a contentSchema. It is drawn from contentSchema and
// written as JSON, which is the string that the event sends.
func (a *analyzer) event(item any, sd seed) value {
	d := drawer{a: a}
	props := a.properties(item)
	var altProps map[string]any
	alt, prop, is, chosen := a.alternative(obj(a.resolved(item)))
	if chosen {
		altProps = a.properties(alt)
	}
	var out objectValue
	for i, name := range sseFields {
		s := mergedSchema(obj(a.resolved(props[name])), obj(a.resolved(altProps[name])))
		var v value
		switch {
		case chosen && prop == name:
			v = litValue{is}
		case s == nil:
			continue
		case isJSONMedia(str(s["contentMediaType"])) && s["contentSchema"] != nil:
			drawn, ok := d.value(s["contentSchema"], sd.derive(i+1), name, 1)
			if !ok {
				drawn = nullValue
			}
			v = jsonTextValue{v: drawn}
		default:
			drawn, ok := d.value(s, sd.derive(i+1), name, 1)
			if !ok {
				continue
			}
			v = drawn
		}
		out.fields = append(out.fields, objectField{name, v})
	}
	return out
}

// mergedSchema returns the schema of a field with the schema of its alternative laid over
// it, as allOf would hold a value to both. If both schemas have a keyword, the keyword of
// the alternative wins. It returns nil if neither schema says anything.
func mergedSchema(base, over map[string]any) map[string]any {
	if base == nil && over == nil {
		return nil
	}
	out := copyMap(base)
	maps.Copy(out, over)
	return out
}

// drawsString reports whether a value drawn from s is a string. That holds if s is a
// string schema, or if each value that s allows is a string.
func (a *analyzer) drawsString(s any) bool {
	sm := obj(a.resolved(s))
	if c, ok := sm["const"]; ok {
		return isString(c)
	}
	if enum := asList(sm["enum"]); len(enum) > 0 {
		return !slices.ContainsFunc(enum, func(v any) bool { return !isString(v) })
	}
	return schemaType(sm) == "string"
}

// opAt names an operation in the way a warning about it does.
type opAt struct{ path, method string }

func (at opAt) op() string { return sentAs(at.method) + " " + at.path }

// servedType returns the Content-Type that a response declares, or "" if the server's
// default, application/json, already says it. A declared type is any other JSON type,
// such as application/problem+json, or any type that is not JSON. "*/*" is read as JSON
// and declares nothing.
func servedType(mt string, isJSON bool) string {
	if mt == "" || mt == "*/*" || isJSON && mediaBase(mt) == "application/json" {
		return ""
	}
	return mt
}

// serverHeaders holds the headers that liar sets itself and that a route may not declare.
// A spec that declares one describes the wire and not the API.
var serverHeaders = map[string]bool{"Content-Length": true, "Transfer-Encoding": true, "Connection": true, "Liar": true}

// responseHeaders returns the headers that a response declares, in order of name. Each
// has its example as its value. If it has none, the value is drawn from its schema, as
// the value of a field is. Content-Type is left out, because the spec says the content of
// a response sets it. A header that the server sets itself is also left out.
func (a *analyzer) responseHeaders(at opAt, r responseInfo) []header {
	declared := obj(r.resp["headers"])
	var out []header
	for i, name := range slices.Sorted(maps.Keys(declared)) {
		canonical := http.CanonicalHeaderKey(name)
		if canonical == "Content-Type" {
			continue
		}
		if serverHeaders[canonical] {
			a.warn(Warning{
				Pointer: opPointer(at.path, at.method, "responses", r.code, "headers", name),
				Op:      at.op(),
				Msg:     fmt.Sprintf("response %s: header %s left out, since liar sets it itself", r.code, name),
			})
			continue
		}
		h, err := a.spec.deref(declared[name])
		if err != nil || h == nil {
			continue
		}
		out = append(out, header{name, a.headerValue(h, name, routeSeed.derive(i+1))})
	}
	return out
}

// headerValue returns the value of a header, as the string that the header holds. It is
// the example of the header. If there is none, it is the example of its schema, and then
// a value drawn from its schema.
func (a *analyzer) headerValue(h map[string]any, name string, sd seed) value {
	if ex, has := exampleOf(a.spec, h, false); has {
		return litValue{headerString(ex)}
	}
	schema := h["schema"]
	sm := obj(a.resolved(schema))
	if v, ok := given(sm); ok {
		return litValue{headerString(v)}
	}
	v, _ := drawer{a: a}.value(schema, sd, name, 0)
	if lit, ok := v.(litValue); ok {
		return litValue{headerString(lit.v)}
	}
	if schemaType(sm) == "string" {
		return v
	}
	return stringValue{v}
}

// headerString returns v as a header carries it, in the simple style that OpenAPI gives a
// header by default. The items of a list are joined with commas. Any other value is
// written as JSON writes it.
func headerString(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []any:
		parts := make([]string, len(v))
		for i, e := range v {
			parts[i] = headerString(e)
		}
		return strings.Join(parts, ",")
	}
	return literalLine(v)
}

// exampleOf returns the example of a media type, a header or a parameter. It is the
// example field, or the first named example if there is no example field. The second
// result, has, tells an example of null from no example.
//
// A named example gives its value as dataValue, which is OpenAPI 3.2, or as value, which
// 3.2 keeps beside it. If it has neither, it gives serializedValue, the example as it is
// sent. That value is read back as JSON if isJSON is true, and used as the string
// itself otherwise. The data form comes first if both forms are given, because a route
// answers with it and it needs no reading. A serialized form that cannot be read back is
// passed over.
func exampleOf(spec *Spec, media map[string]any, isJSON bool) (v any, has bool) {
	all := examplesOf(spec, media, isJSON)
	if len(all) == 0 {
		return nil, false
	}
	return all[0].value, true
}

// namedExample is one example of a media type. Its name is the key in examples, or ""
// for the example field.
type namedExample struct {
	name  string
	value any
}

// examplesOf returns every example of a media type, each read as exampleOf reads it. The
// example field comes first, then the named examples in order of name.
func examplesOf(spec *Spec, media map[string]any, isJSON bool) []namedExample {
	var out []namedExample
	if v, ok := media["example"]; ok {
		out = append(out, namedExample{value: v})
	}
	examples := obj(media["examples"])
	for _, name := range slices.Sorted(maps.Keys(examples)) {
		ex, err := spec.deref(examples[name])
		if err != nil || ex == nil {
			continue
		}
		if v, ok := exampleData(ex, isJSON); ok {
			out = append(out, namedExample{name: name, value: v})
		}
	}
	return out
}

// exampleData returns the value of an Example Object, read as exampleOf reads it.
func exampleData(ex map[string]any, isJSON bool) (any, bool) {
	for _, k := range []string{"dataValue", "value"} {
		if v, ok := ex[k]; ok {
			return v, true
		}
	}
	s, ok := ex["serializedValue"].(string)
	if !ok {
		return nil, false
	}
	if !isJSON {
		return s, true
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, false
	}
	return v, true
}

func isString(v any) bool {
	_, ok := v.(string)
	return ok
}

// exampleValue returns the example of a response as a value. If the schema is a model,
// the example goes through the constructor of the model. A field that the example leaves
// out then still has its default.
func (a *analyzer) exampleValue(schema any, ex any) value {
	if m := a.recordModel(schema); m != nil {
		if _, ok := ex.(map[string]any); ok {
			return newValue{m, litValue{ex}, routeSeed}
		}
	}
	if m := a.listModel(schema); m != nil {
		if items, ok := ex.([]any); ok {
			return modelList(m, items)
		}
	}
	return litValue{ex}
}

// modelList returns an example array of m. Each object in it goes through the
// constructor of m. Any other item stays as it is.
func modelList(m *model, items []any) value {
	out := listValue{items: make([]value, len(items))}
	for i, it := range items {
		if _, isObj := it.(map[string]any); isObj {
			out.items[i] = newValue{m, litValue{it}, routeSeed}
		} else {
			out.items[i] = litValue{it}
		}
	}
	return out
}

// mediaBase returns a media type in lower case without its parameters. For example, it
// returns "application/json" for "Application/JSON; charset=utf-8".
func mediaBase(mt string) string {
	return strings.ToLower(strings.TrimSpace(strings.SplitN(mt, ";", 2)[0]))
}

func isJSONMedia(mt string) bool {
	base := mediaBase(mt)
	return base == "application/json" || base == "text/json" || strings.HasSuffix(base, "+json")
}

// pickMedia returns the media type that a route answers with, its media object, and
// whether it is JSON. The order of preference is application/json, any other JSON type,
// */* read as JSON, and then the first other type.
func pickMedia(content map[string]any) (string, map[string]any, bool) {
	keys := slices.Sorted(maps.Keys(content))
	for _, k := range keys {
		if mediaBase(k) == "application/json" {
			return k, obj(content[k]), true
		}
	}
	for _, k := range keys {
		if isJSONMedia(k) {
			return k, obj(content[k]), true
		}
	}
	if m, ok := content["*/*"]; ok {
		return "*/*", obj(m), true
	}
	if len(keys) > 0 {
		return keys[0], obj(content[keys[0]]), false
	}
	return "", nil, false
}
