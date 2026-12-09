package openapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// exchange is one request to an imported fixture and what its answer must hold. The
// exchanges of each fixture run in order against one mock, so a write shows in what follows
// it.
type exchange struct {
	method, target string
	body           string
	contentType    string
	headers        map[string]string
	wantStatus     int
	want           map[string]any    // dotted path into the JSON body -> the value it holds; "#" is a length
	absent         []string          // dotted paths the body must not have
	wantHeaders    map[string]string // header -> the value it holds
}

// TestStatefulFixturesAnswer holds each row of the table of shapes to what a stateful mock of
// it answers. The record written is the one read back, in the spec's own wrapper, status and
// headers.
func TestStatefulFixturesAnswer(t *testing.T) {
	t.Parallel()
	cases := map[string][]exchange{
		"stateful-lists": {
			{method: "GET", target: "/charges?limit=1", wantStatus: 200, want: map[string]any{"object": "list", "data.#": 1.0, "has_more": false}},
			{method: "POST", target: "/charges", body: `{"amount":700,"currency":"usd"}`, wantStatus: 200, want: map[string]any{"amount": 700.0, "object": "charge"}},
			// Keys that are not all integers are in string order, so the minted "1" comes before "ch_1".
			{method: "GET", target: "/charges?limit=1", wantStatus: 200, want: map[string]any{"data.#": 1.0, "has_more": true, "data.0.amount": 700.0}},
			{method: "GET", target: "/charges?limit=1&starting_after=1", wantStatus: 200, want: map[string]any{"data.0.id": "ch_1", "has_more": false}},
			{method: "POST", target: "/charges/ch_1", body: `{"description":"refund"}`, wantStatus: 200, want: map[string]any{"description": "refund", "amount": 500.0}},
			{method: "GET", target: "/widgets?limit=5", wantStatus: 200, want: map[string]any{"total": 1.0, "items.#": 1.0}},
			{method: "POST", target: "/books/", body: `{"title":"Emma"}`, wantStatus: 201, wantHeaders: map[string]string{"Location": "/books/2"}},
			{method: "GET", target: "/books/?page=1&page_size=1", wantStatus: 200, want: map[string]any{"count": 2.0, "results.#": 1.0, "next": "http://example.com/books/?page=2&page_size=1", "previous": nil}},
			{method: "GET", target: "/books/?page=2&page_size=1", wantStatus: 200, want: map[string]any{"results.0.title": "Emma", "next": nil, "previous": "http://example.com/books/?page=1&page_size=1"}},
			{method: "GET", target: "/orders", wantStatus: 200, want: map[string]any{"_embedded.orders.#": 1.0, "_embedded.orders.0.total": 9.5}},
			{method: "POST", target: "/articles", contentType: "application/vnd.api+json", body: `{"data":{"type":"articles","attributes":{"title":"News"}}}`, wantStatus: 201, want: map[string]any{"data.id": "2", "data.attributes.title": "News"}},
			{method: "GET", target: "/articles", wantStatus: 200, want: map[string]any{"data.#": 2.0, "meta.total": 2.0}},
			{method: "PATCH", target: "/articles/2", contentType: "application/vnd.api+json", body: `{"data":{"type":"articles","attributes":{"title":"Old news"}}}`, wantStatus: 200, want: map[string]any{"data.id": "2", "data.attributes.title": "Old news"}},
			{method: "DELETE", target: "/articles/2", wantStatus: 204},
			{method: "GET", target: "/articles/2", wantStatus: 404},
		},
		"stateful-items": {
			{method: "POST", target: "/tasks", body: `{"title":"a"}`, wantStatus: 201, want: map[string]any{"data.title": "a", "data.id": 2.0, "data.done": false}},
			{method: "PATCH", target: "/tasks/2", body: `{"title":"a","done":true}`, wantStatus: 200, want: map[string]any{"data.title": "a", "data.done": true}},
			{method: "GET", target: "/tasks", wantStatus: 200, want: map[string]any{"data.#": 2.0, "data.1.done": true}},
			{method: "GET", target: "/tasks/9", wantStatus: 404},
			{method: "PUT", target: "/notes/1", body: `{"text":"sell milk"}`, wantStatus: 200, want: map[string]any{"text": "sell milk", "id": 1.0}},
			{method: "PUT", target: "/notes/9", body: `{"text":"x"}`, wantStatus: 404},
		},
		"stateful-paths": {
			{method: "GET", target: "/v2/owners/1/pets/1", wantStatus: 200, want: map[string]any{"ownerId": 1.0}},
			{method: "POST", target: "/v2/owners", body: `{"name":"Bo"}`, wantStatus: 201, want: map[string]any{"id": 2.0}},
			{method: "GET", target: "/v2/owners/2/pets/1", wantStatus: 404},
			{method: "POST", target: "/v2/owners/2/pets", body: `{"name":"Kit"}`, wantStatus: 201, want: map[string]any{"ownerId": 2.0, "id": 2.0, "name": "Kit"}},
			{method: "GET", target: "/v2/owners/2/pets", wantStatus: 200, want: map[string]any{"#": 1.0, "0.name": "Kit"}},
			{method: "GET", target: "/v2/owners/1/pets", wantStatus: 200, want: map[string]any{"#": 1.0, "0.name": "Rex"}},
			{method: "PUT", target: "/v2/owners/1/pets/2", body: `{"name":"Stolen"}`, wantStatus: 404},
			{method: "DELETE", target: "/v2/owners/1/pets/2", wantStatus: 404},
			{method: "PUT", target: "/v2/owners/2/pets/2", body: `{"name":"Kat"}`, wantStatus: 200, want: map[string]any{"ownerId": 2.0, "name": "Kat"}},
			{method: "GET", target: "/v2/settings", wantStatus: 200, want: map[string]any{"theme": "dark", "language": "en"}},
			{method: "PATCH", target: "/v2/settings", contentType: "application/merge-patch+json", body: `{"theme":"light"}`, wantStatus: 200, want: map[string]any{"theme": "light", "language": "en"}},
			{method: "PUT", target: "/v2/settings", body: `{"language":"de"}`, wantStatus: 200},
			{method: "GET", target: "/v2/settings", wantStatus: 200, want: map[string]any{"language": "de"}},
			{method: "PATCH", target: "/v2/me", body: `{"name":"Zed"}`, wantStatus: 200},
			{method: "GET", target: "/v2/owners/1", wantStatus: 200, want: map[string]any{"name": "Alice"}},
		},
		"stateful-sorts": {
			// With no sort asked for, the order is the default, -year. A tie is in the key's order.
			{method: "GET", target: "/books", wantStatus: 200, want: map[string]any{"0.id": 2.0, "1.id": 4.0, "2.id": 3.0, "3.id": 1.0}},
			{method: "GET", target: "/books?sort=title", wantStatus: 200, want: map[string]any{"0.title": "Beloved", "1.title": "Emma", "2.title": "Jazz", "3.title": "Persuasion"}},
			{method: "GET", target: "/books?sort=-title", wantStatus: 200, want: map[string]any{"0.title": "Persuasion", "3.title": "Beloved"}},
			{method: "GET", target: "/books?sort=year", wantStatus: 200, want: map[string]any{"0.id": 1.0, "1.id": 3.0, "2.id": 2.0, "3.id": 4.0}},
			{method: "GET", target: "/books?sort=pages", wantStatus: 400},
			{method: "POST", target: "/books", body: `{"title":"Atonement","year":2001}`, wantStatus: 201, want: map[string]any{"id": 5.0}},
			{method: "GET", target: "/books", wantStatus: 200, want: map[string]any{"#": 5.0, "0.id": 5.0}},
			{method: "GET", target: "/books?sort=title", wantStatus: 200, want: map[string]any{"0.title": "Atonement"}},
			// A list from data/ that keeps nothing sorts too. With no default, it keeps the file's order.
			{method: "GET", target: "/tags", wantStatus: 200, want: map[string]any{"0.label": "red", "1.label": "blue"}},
			{method: "GET", target: "/tags?sort_by=label", wantStatus: 200, want: map[string]any{"0.label": "blue", "1.label": "red"}},
			{method: "GET", target: "/tags?sort_by=-label", wantStatus: 200, want: map[string]any{"0.label": "red", "1.label": "blue"}},
			// A sort that liar does not apply still answers the list.
			{method: "GET", target: "/authors?sort=name&direction=desc", wantStatus: 200, want: map[string]any{"#": 1.0}},
			{method: "GET", target: "/shelves?sort=popular", wantStatus: 200, want: map[string]any{"#": 1.0}},
			// order says which way a list goes. It is no filter on the number in the field order.
			{method: "GET", target: "/chapters?order=asc", wantStatus: 200, want: map[string]any{"#": 1.0}},
			{method: "GET", target: "/chapters?orderBy=title&order=desc", wantStatus: 200, want: map[string]any{"#": 1.0}},
		},
		"stateful-creates": {
			{method: "POST", target: "/apples", body: `{"variety":"fuji"}`, wantStatus: 201, wantHeaders: map[string]string{"Location": "/apples/2"}, want: map[string]any{"variety": "fuji"}},
			{method: "POST", target: "/pears", body: `{"variety":"bosc"}`, wantStatus: 200, want: map[string]any{"id": 2.0, "variety": "bosc"}},
			{method: "POST", target: "/plums", body: `{"ripe":true}`, wantStatus: 201, want: map[string]any{"id": 2.0}},
			{method: "GET", target: "/plums/2", wantStatus: 200, want: map[string]any{"ripe": true}},
			{method: "POST", target: "/figs", body: `{"weight":0.1}`, wantStatus: 202, want: map[string]any{"id": 2.0, "status": "queued"}},
			{method: "GET", target: "/figs/2", wantStatus: 200, want: map[string]any{"weight": 0.1}},
			{method: "POST", target: "/limes", body: `{"code":"L-1"}`, wantStatus: 409},
			{method: "POST", target: "/limes", body: `{"code":"L-2","juicy":true}`, wantStatus: 201},
			{method: "GET", target: "/limes/L-2", wantStatus: 200, want: map[string]any{"juicy": true}},
		},
		"stateful-updates": {
			{method: "PUT", target: "/keys/size", body: `{"name":"size","value":"big"}`, wantStatus: 201, wantHeaders: map[string]string{"Location": "/keys/size"}},
			{method: "PUT", target: "/keys/size", body: `{"name":"size","value":"small"}`, wantStatus: 200},
			{method: "GET", target: "/keys/size", wantStatus: 200, want: map[string]any{"value": "small"}},
			{method: "PUT", target: "/docs/9", body: `{"title":"x"}`, wantStatus: 404},
			// A status that Prefer asks for is answered, and nothing is written.
			{method: "PUT", target: "/docs/1", body: `{"title":"Final"}`, headers: map[string]string{"Prefer": "code=404"}, wantStatus: 404},
			{method: "GET", target: "/docs/1", wantStatus: 200, want: map[string]any{"title": "Draft"}},
			{method: "POST", target: "/docs", body: `{"title":"x"}`, headers: map[string]string{"Prefer": "code=201"}, wantStatus: 201},
			{method: "GET", target: "/docs", wantStatus: 200, want: map[string]any{"#": 1.0}},
			{method: "PATCH", target: "/notes/1", contentType: "application/merge-patch+json", body: `{"pinned":true}`, wantStatus: 200, want: map[string]any{"pinned": true, "text": "hello"}},
			{method: "PATCH", target: "/cards/1", contentType: "application/json-patch+json", body: `[{"op":"add","path":"/labels","value":["a"]},{"op":"add","path":"/labels/-","value":"b"},{"op":"replace","path":"/id","value":5}]`, wantStatus: 200, want: map[string]any{"labels.#": 2.0, "labels.1": "b", "id": 1.0}},
			{method: "PATCH", target: "/cards/1", contentType: "application/json-patch+json", body: `[{"op":"test","path":"/title","value":"nope"},{"op":"remove","path":"/labels"}]`, wantStatus: 422},
			{method: "GET", target: "/cards/1", wantStatus: 200, want: map[string]any{"labels.#": 2.0}},
			{method: "PATCH", target: "/tags/1", contentType: "application/merge-patch+json", body: `{"hidden":true}`, wantStatus: 200, want: map[string]any{"hidden": true, "label": "red"}},
			{method: "PATCH", target: "/tags/1", contentType: "application/json-patch+json", body: `[{"op":"replace","path":"/label","value":"blue"}]`, wantStatus: 200, want: map[string]any{"hidden": true, "label": "blue"}},
			{method: "PATCH", target: "/tags/1", contentType: "application/merge-patch+json", body: `{"label":7}`, wantStatus: 400},
			{method: "GET", target: "/tags/1", wantStatus: 200, want: map[string]any{"label": "blue"}},
			{method: "POST", target: "/customers/cus_1", body: `{"name":"Nia"}`, wantStatus: 200, want: map[string]any{"name": "Nia", "email": "a@example.com"}},
			{method: "PUT", target: "/birds", body: `{"id":1,"name":"jay"}`, wantStatus: 200},
			{method: "GET", target: "/birds/1", wantStatus: 200, want: map[string]any{"name": "jay"}},
			{method: "PUT", target: "/birds", body: `{"id":77,"name":"owl"}`, wantStatus: 404},
		},
		"stateful-deletes": {
			{method: "DELETE", target: "/cups/1", wantStatus: 204},
			{method: "DELETE", target: "/mugs/1", wantStatus: 200, want: map[string]any{"id": 1.0, "colour": "red"}},
			{method: "GET", target: "/mugs/1", wantStatus: 404},
			{method: "DELETE", target: "/jugs/jug_1", wantStatus: 200, want: map[string]any{"id": "jug_1", "object": "jug", "deleted": true}},
			{method: "DELETE", target: "/jugs/jug_1", wantStatus: 404},
		},
		"stateful-schemas": {
			{method: "POST", target: "/pets", body: `{"name":"Kim"}`, wantStatus: 201, want: map[string]any{"id": 2.0, "status": "available", "createdAt": "2025-04-01T12:34:56Z"}},
			{method: "GET", target: "/pets?status=available", wantStatus: 200, want: map[string]any{"#": 2.0}},
			{method: "PATCH", target: "/pets/2", body: `{"status":"sold"}`, wantStatus: 200, want: map[string]any{"status": "sold", "createdAt": "2025-04-01T12:34:56Z", "name": "Kim"}},
			{method: "GET", target: "/pets?status=sold", wantStatus: 200, want: map[string]any{"#": 1.0, "0.name": "Kim"}},
			// A null for a field that the record cannot hold null in leaves the field as it was.
			{method: "PATCH", target: "/pets/2", body: `{"name":null}`, wantStatus: 200, want: map[string]any{"name": "Kim"}},
			// The create sends the group's id where a Device holds the group, so it keeps nothing.
			// The replace sends a Device, and keeps it.
			{method: "POST", target: "/devices", body: `{"name":"tv","group":3}`, wantStatus: 201},
			{method: "GET", target: "/devices", wantStatus: 200, want: map[string]any{"#": 1.0}},
			{method: "PUT", target: "/devices/1", body: `{"name":"tv","group":{"id":3,"name":"den"}}`, wantStatus: 200, want: map[string]any{"group.name": "den"}},
			{method: "GET", target: "/devices/1", wantStatus: 200, want: map[string]any{"name": "tv", "group.id": 3.0}},
			{method: "POST", target: "/sessions", body: `{"device":"tv"}`, wantStatus: 201, want: map[string]any{"startedOn": "2025-04-01", "device": "tv"}},
			{method: "POST", target: "/sessions", body: `{"device":"tv"}`, wantStatus: 201},
			{method: "GET", target: "/sessions", wantStatus: 200, want: map[string]any{"#": 3.0}},
		},
		"stateful-pages": {
			{method: "POST", target: "/a", body: `{"n":"two"}`, wantStatus: 201},
			{method: "POST", target: "/a", body: `{"n":"three"}`, wantStatus: 201},
			{method: "POST", target: "/a", body: `{"n":"four"}`, wantStatus: 201},
			{method: "POST", target: "/a", body: `{"n":"five"}`, wantStatus: 201},
			{method: "GET", target: "/a", wantStatus: 200, want: map[string]any{"#": 2.0}, wantHeaders: map[string]string{"X-Total-Count": "5"}},
			{method: "GET", target: "/a?limit=2&offset=4", wantStatus: 200, want: map[string]any{"#": 1.0, "0.n": "five"}},
			{method: "GET", target: "/b?page=2&per_page=2", wantStatus: 200, want: map[string]any{"0.id": 3.0}, wantHeaders: map[string]string{"Link": `<http://example.com/b?page=3&per_page=2>; rel="next", <http://example.com/b?page=1&per_page=2>; rel="prev"`}},
			{method: "GET", target: "/c?page=0&size=2", wantStatus: 200, want: map[string]any{"totalElements": 5.0, "content.#": 2.0, "content.0.id": 1.0}},
			{method: "GET", target: "/c?page=2&size=2", wantStatus: 200, want: map[string]any{"page": 2.0, "size": 2.0, "content.0.id": 5.0}},
			{method: "GET", target: "/c", wantStatus: 200, want: map[string]any{"page": 0.0, "size": 2.0}},
			{method: "GET", target: "/d?limit=2&starting_after=2", wantStatus: 200, want: map[string]any{"data.0.id": 3.0, "data.1.id": 4.0, "has_more": true}},
			{method: "GET", target: "/d?limit=2&ending_before=3", wantStatus: 200, want: map[string]any{"data.0.id": 1.0, "has_more": true}},
			{method: "GET", target: "/e?limit=2", wantStatus: 200, want: map[string]any{"items.#": 2.0, "next_cursor": "2"}},
			{method: "GET", target: "/e?limit=3", wantStatus: 200, want: map[string]any{"limit": 3.0}},
			{method: "GET", target: "/e", wantStatus: 200, want: map[string]any{"limit": 2.0}},
			{method: "GET", target: "/e?cursor=4&limit=2", wantStatus: 200, want: map[string]any{"items.#": 1.0, "next_cursor": nil}},
			{method: "GET", target: "/f?pageSize=2&pageToken=2", wantStatus: 200, want: map[string]any{"rows.0.id": 3.0, "nextPageToken": "4"}},
			{method: "GET", target: "/f?pageSize=2&pageToken=4", wantStatus: 200, want: map[string]any{"rows.#": 1.0}, absent: []string{"nextPageToken"}},
			{method: "GET", target: "/g?since=3", wantStatus: 200, want: map[string]any{"#": 5.0}},
		},
		"orders": {
			{method: "GET", target: "/orders", wantStatus: 200, want: map[string]any{"limit": 20.0, "offset": 0.0, "total": 1.0}},
			{method: "GET", target: "/orders?limit=7&offset=3", wantStatus: 200, want: map[string]any{"limit": 7.0, "offset": 3.0, "items.#": 0.0}},
		},
		"stateful-hatches": {
			{method: "POST", target: "/logs", body: `{"line":"x"}`, wantStatus: 201},
			{method: "GET", target: "/logs/2", wantStatus: 404},
			{method: "POST", target: "/tickets", body: `{"title":"new"}`, wantStatus: 201, want: map[string]any{"id": 2.0}},
			{method: "PUT", target: "/tickets/2", body: `{"title":"fixed"}`, wantStatus: 200},
			{method: "GET", target: "/tickets/2", wantStatus: 200, want: map[string]any{"title": "fixed"}},
			{method: "GET", target: "/hosts/web1", wantStatus: 200, want: map[string]any{"ip": "10.0.0.1"}},
			{method: "DELETE", target: "/hosts/web1", wantStatus: 204},
			{method: "GET", target: "/hosts/web1", wantStatus: 404},
		},
	}
	for fixture, exchanges := range cases {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, fixture)))
			if err != nil {
				t.Fatal(err)
			}
			s, problems, err := serveSpec(parseFixture(t, rel), Options{}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if len(problems) > 0 {
				t.Fatalf("liar check: %v", problems)
			}
			sendExchanges(t, s, exchanges)
		})
	}
}

// sendExchanges sends each exchange to s in order, and holds its answer to what the exchange
// wants.
func sendExchanges(t *testing.T, s *served, exchanges []exchange) {
	t.Helper()
	// The targets name the spec's own paths, including base, so they are sent as is.
	base := s.plan.base
	s.plan.base = ""
	defer func() { s.plan.base = base }()
	for i, x := range exchanges {
		var body any
		headers := map[string]string{}
		if x.body != "" {
			if err := json.Unmarshal([]byte(x.body), &body); err != nil {
				t.Fatalf("exchange %d: %v", i, err)
			}
			if x.contentType != "" {
				headers["Content-Type"] = x.contentType
			}
		}
		maps.Copy(headers, x.headers)
		ans := s.do(x.method, x.target, body, headers)
		what := fmt.Sprintf("%d: %s %s", i, x.method, x.target)
		if ans.status != x.wantStatus {
			t.Errorf("%s = %d, want %d: %s\n%s", what, ans.status, x.wantStatus, ans.body, lastLines(s.log.String(), 6))
			continue
		}
		got := ans.json()
		for path, want := range x.want {
			v, ok := jsonAt(got, path)
			if wb, _ := json.Marshal(want); !ok || string(mustJSON(v)) != string(wb) {
				t.Errorf("%s: %s = %s (found %v), want %s; body %s", what, path, mustJSON(v), ok, wb, ans.body)
			}
		}
		for _, path := range x.absent {
			if _, ok := jsonAt(got, path); ok {
				t.Errorf("%s: %s is there; body %s", what, path, ans.body)
			}
		}
		for h, want := range x.wantHeaders {
			if g := ans.header.Get(h); g != want {
				t.Errorf("%s: %s = %q, want %q", what, h, g, want)
			}
		}
	}
}

// TestNestedCreateStoresWhatItAnswers checks a create whose body leaves out fields that the
// record requires below its top level (stateful-nested). The create must store a record that
// has those fields. A read at the Location that the create answers is byte for byte the
// create's answer. So is the record in the list. Every answer holds to the spec. A fresh mock
// sent the same requests answers the same bytes. A create that stays stateless answers a
// Location that is a path the mock serves.
func TestNestedCreateStoresWhatItAnswers(t *testing.T) {
	t.Parallel()
	rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, "stateful-nested")))
	if err != nil {
		t.Fatal(err)
	}
	basket := map[string]any{
		"shipping": map[string]any{"city": "Oslo"},
		"items":    []any{map[string]any{"sku": "a", "quantity": 2}, map[string]any{"sku": "b", "quantity": 1, "price": 5}},
	}
	// run sends one sequence to a fresh mock and returns each answer as status, Location and
	// body. The second run is held to these answers.
	run := func(t *testing.T) []string {
		t.Helper()
		s, problems, err := serveSpec(parseFixture(t, rel), Options{}, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if len(problems) > 0 {
			t.Fatalf("liar check: %v", problems)
		}
		var seen []string
		send := func(method, target, path string, body any, want int) answer {
			t.Helper()
			ans := s.do(method, target, body, nil)
			if ans.status != want {
				t.Fatalf("%s %s = %d, want %d: %s\n%s", method, target, ans.status, want, ans.body, lastLines(s.log.String(), 6))
			}
			if problem := s.check(path, method, ans); problem != "" {
				t.Errorf("the answer breaks the spec: %s", problem)
			}
			seen = append(seen, fmt.Sprintf("%d %s %s", ans.status, ans.header.Get("Location"), ans.body))
			return ans
		}

		created := send("POST", "/baskets", "/baskets", basket, 201)
		rec, _ := created.json().(map[string]any)
		for path, want := range map[string]any{
			"items.0.currency": "EUR", // its default, though it gives an example too
			"items.0.color":    "red", // its example
			"items.1.price":    5.0,   // sent, so kept
			"items.1.currency": "EUR",
			"shipping.city":    "Oslo",
			"shipping.method":  "post", // its const
			"shipping.zone":    "eu",   // its enum of one
			"channel":          "web",  // a top-level default, as before
		} {
			if v, ok := jsonAt(rec, path); !ok || fmt.Sprint(v) != fmt.Sprint(want) {
				t.Errorf("created %s = %v (found %v), want %v; body %s", path, v, ok, want, created.body)
			}
		}
		if v, ok := jsonAt(rec, "items.0.price"); !ok || v.(float64) < 1 || v.(float64) > 50000 {
			t.Errorf("created items.0.price = %v (found %v), want a drawn price; body %s", v, ok, created.body)
		}
		loc := created.header.Get("Location")
		if want := fmt.Sprintf("/baskets/%v", rec["id"]); loc != want {
			t.Fatalf("Location = %q, want %q", loc, want)
		}
		if read := send("GET", loc, "/baskets/{basketId}", nil, 200); string(read.body) != string(created.body) {
			t.Errorf("GET %s answered\n%s\nwhere POST answered\n%s", loc, read.body, created.body)
		}
		list := send("GET", "/baskets", "/baskets", nil, 200)
		if !slices.ContainsFunc(asList(list.json()), func(r any) bool { return string(mustJSON(r)) == string(mustJSON(rec)) }) {
			t.Errorf("GET /baskets does not hold the created basket as POST answered it:\n%s", list.body)
		}
		// A replace whose body leaves the same fields out writes nothing.
		send("PUT", loc, "/baskets/{basketId}", map[string]any{"note": "x", "items": []any{map[string]any{"sku": "c", "quantity": 1}}}, 200)
		if read := send("GET", loc, "/baskets/{basketId}", nil, 200); string(read.body) != string(created.body) {
			t.Errorf("GET %s after a stateless PUT answered\n%s\nwhere POST answered\n%s", loc, read.body, created.body)
		}
		second := send("POST", "/baskets", "/baskets", basket, 201)
		if second.header.Get("Location") == loc {
			t.Errorf("a second create answered the first one's Location, %s", loc)
		}

		voucher := send("POST", "/vouchers", "/vouchers", map[string]any{"amount": "ten"}, 201)
		vloc := voucher.header.Get("Location")
		if !regexp.MustCompile(`^/vouchers/[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(vloc) {
			t.Errorf("a stateless create's Location = %q, want the item path with a uuid in it", vloc)
		}
		// The id is drawn and names no record, so the route that serves the path answers its 404.
		if got := send("GET", vloc, "/vouchers/{code}", nil, 404); got.header.Get("Liar") != "" {
			t.Errorf("GET %s was answered by liar (Liar: %s), not by the route", vloc, got.header.Get("Liar"))
		}
		if got := send("POST", "/imports", "/imports", map[string]any{"url": "https://example.com/a.csv"}, 201).header.Get("Location"); got != "/imports" {
			t.Errorf("a stateless create with no item path answers Location %q, want its own path", got)
		}
		return seen
	}
	first, second := run(t), run(t)
	if !slices.Equal(first, second) {
		t.Errorf("the same requests answered\n%s\nthen\n%s", strings.Join(first, "\n"), strings.Join(second, "\n"))
	}
}

// TestStatelessCreateLocationIsAPath checks that, under --stateless, every create is
// stateless and its Location is still a path of the item path's shape. The path holds an id
// drawn from the item parameter's schema (an integer from 1 here). The id is the same every
// time, because it is seeded and not random.
func TestStatelessCreateLocationIsAPath(t *testing.T) {
	t.Parallel()
	rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, "stateful-nested")))
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := serveSpec(parseFixture(t, rel), Options{Stateless: true}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var locations []string
	for range 2 {
		ans := s.do("POST", "/baskets", map[string]any{"items": []any{map[string]any{"sku": "a", "quantity": 1}}}, nil)
		if ans.status != 201 {
			t.Fatalf("POST /baskets = %d: %s", ans.status, ans.body)
		}
		locations = append(locations, ans.header.Get("Location"))
	}
	if !regexp.MustCompile(`^/baskets/[1-9][0-9]*$`).MatchString(locations[0]) || locations[0] != locations[1] {
		t.Errorf("Location = %q then %q, want the same /baskets/<id> twice", locations[0], locations[1])
	}
}

// TestPageLinksAreAbsolute checks that a page names the next and previous pages by absolute
// URL. The URL is built from the Host that the request came with. It appears in the body's
// `format: uri` fields and in the Link header, so a client follows the links as given. The
// answer is also held to the spec. The validator asserts no `uri`, so the exact value
// expected here is what makes the link absolute.
func TestPageLinksAreAbsolute(t *testing.T) {
	t.Parallel()
	const link = `<%[1]sb?page=3&per_page=2>; rel="next", <%[1]sb?page=1&per_page=2>; rel="prev"`
	tests := []struct {
		name, fixture, path, target, host string
		want                              map[string]any // body field -> value, as TestStatefulFixturesAnswer reads it
		wantLink                          string
	}{
		{
			name: "a wrapper's next, at localhost:8080", fixture: "stateful-lists", path: "/books/", host: "localhost:8080",
			target: "/books/?page=1&page_size=1",
			want:   map[string]any{"next": "http://localhost:8080/books/?page=2&page_size=1", "previous": nil},
		},
		{
			name: "a wrapper's previous, at localhost:8080", fixture: "stateful-lists", path: "/books/", host: "localhost:8080",
			target: "/books/?page=2&page_size=1",
			want:   map[string]any{"next": nil, "previous": "http://localhost:8080/books/?page=1&page_size=1"},
		},
		{
			name: "a wrapper's next, at another host", fixture: "stateful-lists", path: "/books/", host: "mock.test:9000",
			target: "/books/?page=1&page_size=1",
			want:   map[string]any{"next": "http://mock.test:9000/books/?page=2&page_size=1"},
		},
		{
			name: "a Link header, at localhost:8080", fixture: "stateful-pages", path: "/b", host: "localhost:8080",
			target: "/b?page=2&per_page=2", wantLink: fmt.Sprintf(link, "http://localhost:8080/"),
		},
		{
			name: "a Link header, at another host", fixture: "stateful-pages", path: "/b", host: "mock.test:9000",
			target: "/b?page=2&per_page=2", wantLink: fmt.Sprintf(link, "http://mock.test:9000/"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, tt.fixture)))
			if err != nil {
				t.Fatal(err)
			}
			s, _, err := serveSpec(parseFixture(t, rel), Options{}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			base := s.plan.base
			s.plan.base = ""
			defer func() { s.plan.base = base }()
			// Each list has a second page once it holds a second record (stateful-lists) or a
			// fifth record (stateful-pages).
			posts := map[string]struct {
				target string
				body   map[string]any
				n      int
			}{
				"stateful-lists": {"/books/", map[string]any{"title": "Emma"}, 1},
				"stateful-pages": {"/b", map[string]any{"n": "x"}, 4},
			}[tt.fixture]
			for range posts.n {
				if ans := s.do("POST", posts.target, posts.body, nil); ans.status/100 != 2 {
					t.Fatalf("POST %s = %d: %s", posts.target, ans.status, ans.body)
				}
			}
			ans := s.do("GET", tt.target, nil, map[string]string{"Host": tt.host})
			if ans.status != 200 {
				t.Fatalf("GET %s = %d: %s", tt.target, ans.status, ans.body)
			}
			if problem := s.check(tt.path, "GET", ans); problem != "" {
				t.Errorf("the answer breaks the spec: %s", problem)
			}
			if got := ans.header.Get("Link"); got != tt.wantLink {
				t.Errorf("Link = %q, want %q", got, tt.wantLink)
			}
			for path, want := range tt.want {
				if v, ok := jsonAt(ans.json(), path); !ok || fmt.Sprint(v) != fmt.Sprint(want) {
					t.Errorf("%s = %v (found %v), want %v; body %s", path, v, ok, want, ans.body)
				}
			}
		})
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// jsonAt returns the value at a dotted path: object fields by name, array elements by
// index, and "#" for an array's length.
func jsonAt(v any, path string) (any, bool) {
	for p := range strings.SplitSeq(path, ".") {
		switch c := v.(type) {
		case map[string]any:
			next, ok := c[p]
			if !ok {
				return nil, false
			}
			v = next
		case []any:
			if p == "#" {
				v = float64(len(c))
				continue
			}
			i, err := strconv.Atoi(p)
			if err != nil || i >= len(c) {
				return nil, false
			}
			v = c[i]
		default:
			return nil, false
		}
	}
	return v, true
}

// TestImportedErrorsAnswerACodeAndAMessage checks the body of an error that an imported mock
// answers. An error that the spec declares in its shared error shape gets a code named for its
// status, and the spec's description of the error as the message. An error that liar makes
// itself gets the same kind of code and liar's own message, because the spec gives neither
// value. In the Problem shape of errors-default, status holds the status.
func TestImportedErrorsAnswerACodeAndAMessage(t *testing.T) {
	t.Parallel()
	cases := map[string][]exchange{
		"orders": {
			{method: "GET", target: "/orders/9", wantStatus: 404, want: map[string]any{"code": "not_found", "message": "No order has this id."}},
			{method: "GET", target: "/customers/9", wantStatus: 404, want: map[string]any{"code": "not_found", "message": "No customer has this id."}},
			{method: "POST", target: "/orders", body: `{"customer_id":1}`, wantStatus: 400, want: map[string]any{"code": "bad_request", "message": "The body is not valid JSON, or breaks `OrderCreate`."}},
			{method: "POST", target: "/orders", body: `{"customer_id":1,"lines":[{"product_id":1,"quantity":1}]}`, headers: map[string]string{"Prefer": "code=422"}, wantStatus: 422,
				want: map[string]any{"code": "unprocessable_content", "message": "The body names a customer or a product that does not exist."}},
			{method: "GET", target: "/nowhere", wantStatus: 404, want: map[string]any{"code": "not_found", "message": "no route matches GET /nowhere"}},
			{method: "DELETE", target: "/orders", wantStatus: 405, want: map[string]any{"code": "method_not_allowed"}},
		},
		"errors-default": {
			{method: "GET", target: "/widgets", headers: map[string]string{"Prefer": "code=500"}, wantStatus: 500, want: map[string]any{"status": 500.0, "Detail": "an error"}},
			{method: "GET", target: "/nowhere", wantStatus: 404, want: map[string]any{"status": 404.0}},
		},
	}
	for fixture, exchanges := range cases {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			rel, err := filepath.Rel(fixtures, specFile(t, filepath.Join(fixtures, fixture)))
			if err != nil {
				t.Fatal(err)
			}
			s, problems, err := serveSpec(parseFixture(t, rel), Options{}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if len(problems) > 0 {
				t.Fatalf("liar check: %v", problems)
			}
			sendExchanges(t, s, exchanges)
		})
	}
}
