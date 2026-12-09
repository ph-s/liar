package openapi

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// graphLines returns the resource graph that analyze built for a spec, with a line for each
// fact. The facts are each store, its key and what a create sets; each family and its parents;
// the wrapper and page of each list; each write; and each miss, with the reason.
func graphLines(p *Plan) []string {
	var out []string
	for _, sp := range p.stores {
		line := fmt.Sprintf("store %s: model %s", sp.name, sp.model.name)
		if sp.singleton != "" {
			line += ", singleton at " + sp.singleton
		} else {
			line += fmt.Sprintf(", key %s (%s)", sp.key, sp.keyType)
		}
		for _, st := range sp.stamps {
			line += ", stamps " + st.field
		}
		for _, k := range slices.Sorted(maps.Keys(sp.defaults)) {
			line += fmt.Sprintf(", default %s=%v", k, sp.defaults[k])
		}
		out = append(out, line)
		for _, f := range sp.families {
			fl := fmt.Sprintf("  family %s -> %s {%s}", f.collection, f.item, f.param)
			for _, pk := range f.parents {
				fl += fmt.Sprintf(", parent {%s} is %s (%s)", pk.param, pk.field, pk.typ)
			}
			out = append(out, fl)
		}
	}
	var ops []string
	for _, rf := range p.routes {
		for _, pattern := range rf.paths {
			for _, o := range rf.ops[pattern] {
				switch {
				case o.write != nil:
					w := o.write
					l := fmt.Sprintf("%s %s: %s %s", o.method, pattern, w.store.name, w.describe())
					if w.wrap != nil {
						l += ", body at " + strings.Join(w.wrap, ".")
					}
					if len(w.ignore) > 0 {
						l += ", ignores " + strings.Join(w.ignore, " ")
					}
					if w.conflict != "" {
						l += ", conflict " + w.conflict
					}
					if w.kind == writePatch {
						l += ", invalid " + w.invalid
					}
					for i, f := range w.fills {
						if i == 0 {
							l += ", fills"
						}
						l += " " + f.String() + "=" + f.from
					}
					for i, f := range w.computed {
						if i == 0 {
							l += ", computes"
						}
						l += " " + f.String()
					}
					ops = append(ops, l)
				case o.list != nil:
					l := fmt.Sprintf("%s %s: lists %s", o.method, pattern, o.list.model.name)
					if o.stored == nil {
						l += " from data/"
					}
					if o.list.wrap != nil {
						l += " at " + strings.Join(o.list.wrap, ".")
					}
					for _, m := range o.list.meta {
						l += fmt.Sprintf(", %s = %s", strings.Join(m.path, "."), m.code)
					}
					if o.list.page != nil {
						l += ", " + o.list.page.describe()
					}
					if o.family != nil && len(o.family.parents) > 0 {
						l += ", under its parents"
					}
					ops = append(ops, l)
				case o.lookup != nil:
					l := fmt.Sprintf("%s %s: reads %s by %s", o.method, pattern, o.lookup.model.name, o.lookup.field)
					if o.stored == nil {
						l += " from data/"
					}
					if o.lookup.wrap != nil {
						l += " at " + strings.Join(o.lookup.wrap, ".")
					}
					if o.family != nil && len(o.family.parents) > 0 {
						l += ", under its parents"
					}
					ops = append(ops, l)
				case o.single != nil:
					ops = append(ops, fmt.Sprintf("%s %s: reads the singleton %s", o.method, pattern, o.single.name))
				}
			}
		}
	}
	slices.Sort(ops)
	out = append(out, ops...)
	for _, m := range p.report.Misses {
		out = append(out, fmt.Sprintf("miss %s: %s", strings.Join(m.Paths, " "), m.Why))
	}
	return out
}

// TestResourceGraph checks the resource graph that analyze builds for each row of the table of
// shapes. It holds the graph to what the row is about, before anything is emitted from it.
func TestResourceGraph(t *testing.T) {
	t.Parallel()
	for _, tt := range graphCases {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			p, _ := analyzeFixture(t, filepath.Join(tt.fixture, "openapi.yaml"))
			got := graphLines(p)
			if !slices.Equal(got, tt.want) {
				t.Errorf("graph =\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(tt.want, "\n\t"))
			}
		})
	}
}

var graphCases = []struct {
	fixture string
	want    []string
}{
	{
		fixture: "stateful-lists",
		want: []string{
			"store ArticleResource: model ArticleResource, key id (string)",
			"  family /articles -> /articles/{id} {id}",
			"store Book: model Book, key id (integer)",
			"  family /books -> /books/{id} {id}",
			"store Charge: model Charge, key id (string)",
			"  family /charges -> /charges/{charge} {charge}",
			"store Order: model Order, key id (integer)",
			"  family /orders -> /orders/{orderId} {orderId}",
			"store Thing: model Thing, key id (integer)",
			"  family /things -> /things/{id} {id}",
			"store Widget: model Widget, key id (integer)",
			"  family /widgets -> /widgets/{widgetId} {widgetId}",
			"DELETE /articles/{id}: ArticleResource removes",
			"DELETE /orders/{orderId}: Order removes",
			"DELETE /things/{id}: Thing removes",
			"GET /articles/{id}: reads ArticleResource by id at data",
			"GET /articles: lists ArticleResource at data, meta.total = page.total",
			"GET /books/{id}: reads Book by id",
			"GET /books: lists Book at results, count = page.total, next = api.link(req, page.next), previous = api.link(req, page.prev), pages by page and page_size (from 1)",
			"GET /charges/{charge}: reads Charge by id",
			"GET /charges: lists Charge at data, has_more = page.hasMore, pages by the key in starting_after and ending_before and limit",
			"GET /orders/{orderId}: reads Order by id",
			"GET /orders: lists Order at _embedded.orders",
			"GET /things/{id}: reads Thing by id",
			"GET /things: lists Thing",
			"GET /widgets/{widgetId}: reads Widget by id",
			"GET /widgets: lists Widget at items, total = page.total, pages by limit and offset",
			"PATCH /articles/{id}: ArticleResource merges, body at data, ignores id",
			"POST /articles: ArticleResource creates, body at data, ignores id",
			"POST /books: Book creates, ignores id",
			"POST /charges/{charge}: Charge merges, ignores id",
			"POST /charges: Charge creates, ignores id",
			"POST /orders: Order creates, ignores id",
			"POST /things: Thing creates, ignores id",
			"POST /widgets: Widget creates",
			"PUT /books/{id}: Book replaces, ignores id",
		},
	},
	{
		fixture: "stateful-items",
		want: []string{
			"store AuthorResource: model AuthorResource, key id (string)",
			"  family /authors -> /authors/{id} {id}",
			"store Note: model Note, key id (integer)",
			"  family /notes -> /notes/{noteId} {noteId}",
			"store Task: model Task, key id (integer), default done=false",
			"  family /tasks -> /tasks/{taskId} {taskId}",
			"DELETE /authors/{id}: AuthorResource removes",
			"DELETE /notes/{noteId}: Note removes",
			"DELETE /tasks/{taskId}: Task removes",
			"GET /authors/{id}: reads AuthorResource by id at data",
			"GET /authors: lists AuthorResource at data",
			"GET /notes/{noteId}: reads Note by id",
			"GET /notes: lists Note",
			"GET /tasks/{taskId}: reads Task by id at data",
			"GET /tasks: lists Task at data",
			"PATCH /tasks/{taskId}: Task merges, ignores id",
			"POST /authors: AuthorResource creates, body at data, ignores id",
			"POST /notes: Note creates, ignores id",
			"POST /tasks: Task creates, ignores id",
			"PUT /notes/{noteId}: Note replaces, ignores id",
		},
	},
	{
		fixture: "stateful-keys",
		want: []string{
			"store Box: model Box, key id (integer)",
			"  family /boxes -> /boxes/{BoxID} {BoxID}",
			"store Crate: model Crate, key id (integer)",
			"  family /crates -> /crates/{crate_id} {crate_id}",
			"store Creature: model Creature, key id (integer)",
			"  family /animals -> /animals/{animalId} {animalId}",
			"store Device: model Device, key id (uuid)",
			"  family /devices -> /devices/{deviceId} {deviceId}",
			"store Gadget: model Gadget, key id (integer)",
			"  family /gadgets -> /gadgets/{id} {id}",
			"store Member: model Member, key username (string)",
			"  family /members -> /members/{username} {username}",
			"store Page: model Page, key slug (string)",
			"  family /pages -> /pages/{slug} {slug}",
			"store Toy: model Toy, key id (integer)",
			"  family /toys -> /toys/{toyId} {toyId}",
			"DELETE /animals/{animalId}: Creature removes",
			"DELETE /boxes/{BoxID}: Box removes",
			"DELETE /crates/{crate_id}: Crate removes",
			"DELETE /devices/{deviceId}: Device removes",
			"DELETE /gadgets/{id}: Gadget removes",
			"DELETE /members/{username}: Member removes",
			"DELETE /pages/{slug}: Page removes",
			"DELETE /toys/{toyId}: Toy removes",
			"GET /animals/{animalId}: reads Creature by id",
			"GET /animals: lists Creature",
			"GET /boxes/{BoxID}: reads Box by id",
			"GET /boxes: lists Box",
			"GET /crates/{crate_id}: reads Crate by id",
			"GET /crates: lists Crate",
			"GET /devices/{deviceId}: reads Device by id",
			"GET /devices: lists Device",
			"GET /gadgets/{id}: reads Gadget by id",
			"GET /gadgets: lists Gadget",
			"GET /members/{username}: reads Member by username",
			"GET /members: lists Member",
			"GET /pages/{slug}: reads Page by slug",
			"GET /pages: lists Page",
			"GET /plants: lists Plant from data/",
			"GET /toys/{toyId}: reads Toy by id",
			"GET /toys: lists Toy",
			"POST /animals: Creature creates, ignores id",
			"POST /boxes: Box creates, ignores id",
			"POST /crates: Crate creates, ignores id",
			"POST /devices: Device creates, ignores id",
			"POST /gadgets: Gadget creates, ignores id",
			"POST /members: Member creates",
			"POST /pages: Page creates",
			"POST /toys: Toy creates, ignores id",
			"PUT /members/{username}: Member replaces",
			"miss /plants /plants/{ref}: {ref} names no field of Plant; x-liar-key on the path names the one it is",
		},
	},
	{
		fixture: "stateful-paths",
		want: []string{
			"store Dog: model Dog, key id (integer)",
			"  family /dog -> /dog/{dogId} {dogId}",
			"store Owner: model Owner, key id (integer)",
			"  family /owners -> /owners/{ownerId} {ownerId}",
			"store Pet: model Pet, key id (integer)",
			"  family /owners/{ownerId}/pets -> /owners/{ownerId}/pets/{petId} {petId}, parent {ownerId} is ownerId (integer)",
			"store Settings: model Settings, singleton at /settings",
			"DELETE /dog/{dogId}: Dog removes",
			"DELETE /owners/{ownerId}/pets/{petId}: Pet removes",
			"GET /dog/{dogId}: reads Dog by id",
			"GET /dog: lists Dog",
			"GET /owners/{ownerId}/pets/{petId}: reads Pet by id, under its parents",
			"GET /owners/{ownerId}/pets: lists Pet, under its parents",
			"GET /owners/{ownerId}: reads Owner by id",
			"GET /owners: lists Owner",
			"GET /settings: reads the singleton Settings",
			"PATCH /settings: Settings merges",
			"POST /dog: Dog creates, ignores id",
			"POST /owners/{ownerId}/pets: Pet creates, ignores id ownerId",
			"POST /owners: Owner creates, ignores id",
			"PUT /owners/{ownerId}/pets/{petId}: Pet replaces, ignores id ownerId",
			"PUT /settings: Settings replaces",
			"miss /me: Owner is a keyed resource, and /me names none of its records",
		},
	},
	{
		fixture: "stateful-creates",
		want: []string{
			"store Apple: model Apple, key id (integer)",
			"  family /apples -> /apples/{appleId} {appleId}",
			"store Fig: model Fig, key id (integer)",
			"  family /figs -> /figs/{figId} {figId}",
			"store Lime: model Lime, key code (string)",
			"  family /limes -> /limes/{code} {code}",
			"store Pear: model Pear, key id (integer)",
			"  family /pears -> /pears/{pearId} {pearId}",
			"store Plum: model Plum, key id (integer)",
			"  family /plums -> /plums/{plumId} {plumId}",
			"GET /apples/{appleId}: reads Apple by id",
			"GET /apples: lists Apple",
			"GET /figs/{figId}: reads Fig by id",
			"GET /figs: lists Fig",
			"GET /limes/{code}: reads Lime by code",
			"GET /limes: lists Lime",
			"GET /pears/{pearId}: reads Pear by id",
			"GET /pears: lists Pear",
			"GET /plums/{plumId}: reads Plum by id",
			"GET /plums: lists Plum",
			"POST /apples: Apple creates, ignores id",
			"POST /figs: Fig creates, ignores id",
			"POST /limes: Lime creates, conflict 409",
			"POST /pears: Pear creates, ignores id",
			"POST /plums: Plum creates, ignores id",
		},
	},
	{
		fixture: "stateful-updates",
		want: []string{
			"store Bird: model Bird, key id (integer)",
			"  family /birds -> /birds/{birdId} {birdId}",
			"store Card: model Card, key id (integer)",
			"  family /cards -> /cards/{cardId} {cardId}",
			"store Customer: model Customer, key id (string)",
			"  family /customers -> /customers/{customer} {customer}",
			"store Doc: model Doc, key id (integer)",
			"  family /docs -> /docs/{docId} {docId}",
			"store Key: model Key, key name (string)",
			"  family /keys -> /keys/{name} {name}",
			"store Note: model Note, key id (integer)",
			"  family /notes -> /notes/{noteId} {noteId}",
			"store Tag: model Tag, key id (integer)",
			"  family /tags -> /tags/{tagId} {tagId}",
			"DELETE /keys/{name}: Key removes",
			"GET /birds/all: lists Bird",
			"GET /birds/{birdId}: reads Bird by id",
			"GET /cards/{cardId}: reads Card by id",
			"GET /cards: lists Card",
			"GET /customers/{customer}: reads Customer by id",
			"GET /customers: lists Customer",
			"GET /docs/{docId}: reads Doc by id",
			"GET /docs: lists Doc",
			"GET /keys/{name}: reads Key by name",
			"GET /keys: lists Key",
			"GET /notes/{noteId}: reads Note by id",
			"GET /notes: lists Note",
			"GET /tags/{tagId}: reads Tag by id",
			"GET /tags: lists Tag",
			"PATCH /cards/{cardId}: Card applies a JSON Patch, invalid 422",
			"PATCH /notes/{noteId}: Note merges, ignores id",
			"PATCH /tags/{tagId}: Tag applies a JSON Patch, or merges a merge patch, ignores id, invalid 400",
			"POST /birds: Bird creates",
			"POST /cards: Card creates, ignores id",
			"POST /customers/{customer}: Customer merges, ignores id",
			"POST /customers: Customer creates, ignores id",
			"POST /docs: Doc creates, ignores id",
			"POST /notes: Note creates, ignores id",
			"POST /tags: Tag creates, ignores id",
			"PUT /birds: Bird replaces the record its body's id names",
			"PUT /docs/{docId}: Doc replaces, ignores id",
			"PUT /keys/{name}: Key replaces, or creates the record its key names",
		},
	},
	{
		fixture: "stateful-deletes",
		want: []string{
			"store Cup: model Cup, key id (integer)",
			"  family /cups -> /cups/{cupId} {cupId}",
			"store Jug: model Jug, key id (string)",
			"  family /jugs -> /jugs/{jug} {jug}",
			"store Mug: model Mug, key id (integer)",
			"  family /mugs -> /mugs/{mugId} {mugId}",
			"DELETE /cups/{cupId}: Cup removes",
			"DELETE /jugs/{jug}: Jug removes",
			"DELETE /mugs/{mugId}: Mug removes",
			"GET /cups/{cupId}: reads Cup by id",
			"GET /cups: lists Cup",
			"GET /jugs/{jug}: reads Jug by id",
			"GET /jugs: lists Jug",
			"GET /mugs/{mugId}: reads Mug by id",
			"GET /mugs: lists Mug",
			"POST /cups: Cup creates, ignores id",
			"POST /jugs: Jug creates, ignores id",
			"POST /mugs: Mug creates, ignores id",
		},
	},
	{
		fixture: "stateful-schemas",
		want: []string{
			"store Animal: model Animal, key id (integer), stamps createdAt, default status=available",
			"  family /pets -> /pets/{petId} {petId}",
			"store Device: model Device, key id (integer)",
			"  family /devices -> /devices/{deviceId} {deviceId}",
			"store Session: model Session, key id (uuid), stamps startedOn",
			"  family /sessions -> /sessions/{sessionId} {sessionId}",
			"DELETE /sessions/{sessionId}: Session removes",
			"GET /devices/{deviceId}: reads Device by id",
			"GET /devices: lists Device",
			"GET /pets/{petId}: reads Animal by id",
			"GET /pets: lists Animal",
			"GET /sessions/{sessionId}: reads Session by id",
			"GET /sessions: lists Session",
			"PATCH /pets/{petId}: Animal merges, ignores createdAt id",
			"POST /pets: Animal creates, ignores createdAt id",
			"POST /sessions: Session creates, ignores id startedOn",
			"PUT /devices/{deviceId}: Device replaces, ignores id",
		},
	},
	{
		fixture: "stateful-pages",
		want: []string{
			"store Row: model Row, key id (integer)",
			"  family /a -> /a/{id} {id}",
			"  family /b -> /b/{id} {id}",
			"  family /c -> /c/{id} {id}",
			"  family /d -> /d/{id} {id}",
			"  family /e -> /e/{id} {id}",
			"  family /f -> /f/{id} {id}",
			"  family /g -> /g/{id} {id}",
			"GET /a/{id}: reads Row by id",
			"GET /a: lists Row, pages by limit and offset",
			"GET /b/{id}: reads Row by id",
			"GET /b: lists Row, pages by page and per_page (from 1)",
			"GET /c/{id}: reads Row by id",
			"GET /c: lists Row at content, page = page.page, size = page.size, totalElements = page.total, pages by page and size (from 0)",
			"GET /d/{id}: reads Row by id",
			"GET /d: lists Row at data, has_more = page.hasMore, pages by the key in starting_after and ending_before and limit",
			"GET /e/{id}: reads Row by id",
			"GET /e: lists Row at items, limit = page.size, next_cursor = page.nextToken, pages by the token in cursor and limit",
			"GET /f/{id}: reads Row by id",
			"GET /f: lists Row at rows, nextPageToken = page.nextToken, pages by the token in pageToken and pageSize",
			"GET /g/{id}: reads Row by id",
			"GET /g: lists Row, does not read since, so it answers every record",
			"POST /a: Row creates, ignores id",
			"POST /b: Row creates, ignores id",
			"POST /c: Row creates, ignores id",
			"POST /d: Row creates, ignores id",
			"POST /e: Row creates, ignores id",
			"POST /f: Row creates, ignores id",
			"POST /g: Row creates, ignores id",
		},
	},
	{
		fixture: "stateful-hatches",
		want: []string{
			"store Host: model Host, key hostname (string)",
			"  family /hosts -> /hosts/{name} {name}",
			"store tickets: model Ticket, key id (integer)",
			"  family /tickets -> /tickets/{ticketId} {ticketId}",
			"DELETE /hosts/{name}: Host removes",
			"GET /hosts/{name}: reads Host by hostname",
			"GET /hosts: lists Host",
			"GET /logs/{logId}: reads Log by id from data/",
			"GET /logs: lists Log from data/",
			"GET /tickets/{ticketId}: reads Ticket by id",
			"POST /hosts: Host creates",
			"POST /tickets: tickets creates, ignores id",
			"PUT /tickets/{ticketId}: tickets replaces, ignores id",
			"miss /logs /logs/{logId}: x-liar-resource is false",
		},
	},
	{
		// A create fills what its own schemas leave out below the top level. A replace that would
		// store the same gaps writes nothing.
		fixture: "stateful-nested",
		want: []string{
			"store Basket: model Basket, key id (integer), stamps createdAt, default channel=web",
			"  family /baskets -> /baskets/{basketId} {basketId}",
			"DELETE /baskets/{basketId}: Basket removes",
			"GET /baskets/{basketId}: reads Basket by id",
			"GET /baskets: lists Basket",
			"GET /vouchers/{code}: reads Voucher by code from data/",
			"GET /vouchers: lists Voucher from data/",
			"PATCH /baskets/{basketId}: Basket merges, ignores createdAt id total",
			"POST /baskets: Basket creates, ignores createdAt id total, fills items[].color=example items[].currency=default items[].price=drawn shipping.method=const shipping.zone=example, computes status total",
			"miss /vouchers /vouchers/{code}: nothing on /vouchers or /vouchers/{code} writes a Voucher",
		},
	},
}
