// Relations through the real worker: ids sent as numbers
// or with stray whitespace name the same person and the same record, a
// record keeps the references it carries as links, and a property an admin
// linked to a model relates new occurrences — and only new ones.
package worker

import (
	"context"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/modules/entities"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/users"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// feed processes one queue item of the given kind through the full path.
func feed(t *testing.T, w *Worker, kind, body string) error {
	t.Helper()
	return w.process(context.Background(), &models.QueueItem{
		Id: models.NewId(), Kind: kind, AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend, Body: []byte(body),
		Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	})
}

func mustFeed(t *testing.T, w *Worker, kind, body string) {
	t.Helper()
	if err := feed(t, w, kind, body); err != nil {
		t.Fatalf("process %s %s: %v", kind, body, err)
	}
}

// freshWorker is a second worker on the same database with its own module
// registry — and so its own caches, the state a restarted process (or the
// 30 s refresh) would start from.
func freshWorker(s *store.Store, q *queue.Queue) *Worker {
	reg := module.NewRegistry(events.Mod(s), webstats.Mod(s), users.Mod(s), entities.Mod(s))
	return New(s, q, reg)
}

func entityDoc(t *testing.T, s *store.Store, model, id string) models.Entity {
	t.Helper()
	var e models.Entity
	if err := s.Database().Collection(store.ColEntities).FindOne(context.Background(),
		bson.M{"_id": tsc.Id(models.EntityId(model, id))}).Decode(&e); err != nil {
		t.Fatalf("entity %s/%s: %v", model, id, err)
	}
	return e
}

// TestNumericAndPaddedIdsNameOneRecord: a database row id sent as a
// number, the same id as a string, and a user id padded with whitespace on
// the profile endpoint all land on one person and one record.
func TestNumericAndPaddedIdsNameOneRecord(t *testing.T) {
	w, s, _ := testWorker(t)
	track := `{"items":[
		{"event":"order_completed","id":7,"user_id":42,"models":[{"model":"order","id":1001}]},
		{"model":"order","id":1001.0,"data":{"total":5}}]}`
	mustFeed(t, w, "track", track)
	mustFeed(t, w, "track", track) // a verbatim retry moves nothing
	mustFeed(t, w, "user", `{"user_id":" 42 ","name":"Ada"}`)
	mustFeed(t, w, "item", `{"model":"user","id":42,"data":{"plan":"pro"}}`)
	mustFeed(t, w, "event", `{"event_key":"login","user_id":"42 "}`)
	mustFeed(t, w, "item", `{"event":"refund_issued","models":[{"model":"order","id":"1001"}]}`)

	if n := count(t, s, store.ColUsers, bson.M{}); n != 1 {
		t.Fatalf("profiles = %d, want 1 — numeric, string and padded ids split one person", n)
	}
	var u models.User
	if err := s.Database().Collection(store.ColUsers).FindOne(context.Background(), bson.M{"_id": tsc.Id("42")}).Decode(&u); err != nil {
		t.Fatalf("profile 42: %v", err)
	}
	if u.Name != "Ada" || u.Custom["plan"] != "pro" {
		t.Errorf("profile = name %q custom %v, want Ada and plan pro on one document", u.Name, u.Custom)
	}
	if n := count(t, s, store.ColEntities, bson.M{"model_key": "order"}); n != 1 {
		t.Fatalf("order entities = %d, want 1", n)
	}
	e := entityDoc(t, s, "order", "1001")
	if e.Data["total"] != int32(5) && e.Data["total"] != float64(5) && e.Data["total"] != int64(5) {
		t.Errorf("order data = %v, want total 5 merged onto the referenced entity", e.Data)
	}
	if e.Occurrences != 2 {
		t.Errorf("order occurrences = %d, want 2 (the completed order once, the refund once)", e.Occurrences)
	}
	if n := count(t, s, store.ColOccurrences, bson.M{"_id": tsc.Id("7")}); n != 1 {
		t.Errorf("occurrence 7 stored %d times, want 1", n)
	}
	if n := count(t, s, store.ColAggUser, bson.M{"user_id": "42"}); n != 2 {
		t.Errorf("agg_user rows for 42 = %d, want 2 (order_completed, login)", n)
	}

	// Any other JSON type is still a malformed item.
	if err := feed(t, w, "event", `{"event_key":"x","user_id":true}`); err == nil {
		t.Error("a boolean user_id was accepted, want the item to fail")
	}
}

// TestRecordLinksAreKept: a record's references become its links —
// added, deduplicated, never itself — and still materialize their targets
// without moving a counter.
func TestRecordLinksAreKept(t *testing.T) {
	w, s, _ := testWorker(t)
	rec := `{"model":"card","id":"c1","data":{"last4":"4242"},
		"models":[{"model":"account","id":"a1"},{"model":"card","id":"c1"}]}`
	mustFeed(t, w, "entity", rec)
	mustFeed(t, w, "entity", rec)

	card := entityDoc(t, s, "card", "c1")
	if len(card.Refs) != 1 || card.Refs[0] != (models.ModelRef{Model: "account", Id: "a1"}) {
		t.Fatalf("card links = %v, want exactly account/a1 (no self link, no duplicate)", card.Refs)
	}
	if card.Occurrences != 0 {
		t.Errorf("card occurrences = %d, want 0 — a record moves no counter", card.Occurrences)
	}
	if a := entityDoc(t, s, "account", "a1"); a.Occurrences != 0 {
		t.Errorf("account occurrences = %d, want 0", a.Occurrences)
	}

	mustFeed(t, w, "entity", `{"model":"card","id":"c1","models":[{"model":"account","id":"a2"}]}`)
	if card = entityDoc(t, s, "card", "c1"); len(card.Refs) != 2 {
		t.Errorf("card links after a second account = %v, want both accounts", card.Refs)
	}
	if card.Data["last4"] != "4242" {
		t.Errorf("card data = %v, want the first record's data kept", card.Data)
	}
}

// TestPropertyLinksRelateNewOccurrences: once a property is linked to
// a model, new occurrences relate to the record its value names — counted
// like a reference, numbers read like ids, no duplicate when the payload
// already referenced it — while occurrences received before stay as they
// were.
func TestPropertyLinksRelateNewOccurrences(t *testing.T) {
	ctx := context.Background()
	w, s, q := testWorker(t)
	mustFeed(t, w, "event", `{"event_key":"refund_issued","id":"before","properties":{"order_id":"o7"}}`)
	mustFeed(t, w, "entity", `{"model":"order","id":"o1"}`)

	if _, err := s.Data(tsc).C(store.ColProperties).UpdateByID(ctx,
		tsc.Id(events.PropertyId(events.PropertyKindEvent, "refund_issued", "order_id")),
		bson.M{"$set": bson.M{"ref_model": "order"}}); err != nil {
		t.Fatal(err)
	}
	// The first worker cached "no links" for 30 s; a fresh one reads the
	// link, as the running worker would after its refresh.
	w = freshWorker(s, q)
	mustFeed(t, w, "event", `{"event_key":"refund_issued","id":"after","properties":{"order_id":" o7 "}}`)
	mustFeed(t, w, "event", `{"event_key":"refund_issued","id":"after","properties":{"order_id":" o7 "}}`)
	mustFeed(t, w, "event", `{"event_key":"refund_issued","id":"numeric","properties":{"order_id":1001}}`)
	mustFeed(t, w, "event", `{"event_key":"refund_issued","id":"both",
		"models":[{"model":"order","id":"o7"}],"properties":{"order_id":"o7"}}`)
	mustFeed(t, w, "event", `{"event_key":"refund_issued","id":"junk","properties":{"order_id":{"nested":1}}}`)
	// Another event's property of the same name is not linked.
	mustFeed(t, w, "event", `{"event_key":"order_viewed","properties":{"order_id":"o7"}}`)

	var before models.Occurrence
	if err := s.Database().Collection(store.ColOccurrences).FindOne(ctx, bson.M{"_id": tsc.Id("before")}).Decode(&before); err != nil {
		t.Fatal(err)
	}
	if len(before.Models) != 0 {
		t.Errorf("occurrence from before the link relates to %v — links are forward-only", before.Models)
	}
	var both models.Occurrence
	if err := s.Database().Collection(store.ColOccurrences).FindOne(ctx, bson.M{"_id": tsc.Id("both")}).Decode(&both); err != nil {
		t.Fatal(err)
	}
	if len(both.Models) != 1 {
		t.Errorf("occurrence carrying the reference and the linked property relates %v, want it once", both.Models)
	}
	if o7 := entityDoc(t, s, "order", "o7"); o7.Occurrences != 2 {
		t.Errorf("order o7 occurrences = %d, want 2 (after, both — retry and other event excluded)", o7.Occurrences)
	}
	if n := entityDoc(t, s, "order", "1001"); n.Occurrences != 1 {
		t.Errorf("order 1001 occurrences = %d, want 1 — a number reads as its id", n.Occurrences)
	}
	var agg models.AggEntity
	if err := s.Database().Collection(store.ColAggEntity).FindOne(ctx,
		bson.M{"_id": tsc.Id(models.AggEntityId("order", "o7", "refund_issued"))}).Decode(&agg); err != nil {
		t.Fatalf("per-entity counter: %v", err)
	}
	if agg.Count != 2 {
		t.Errorf("order o7 refund_issued counter = %d, want 2", agg.Count)
	}
	if n := count(t, s, store.ColEntities, bson.M{"model_key": "order"}); n != 3 {
		t.Errorf("orders = %d, want 3 (o1, o7, 1001) — the object value must name nothing", n)
	}
}

func TestSuggestedModel(t *testing.T) {
	keys := []string{"order", "support_ticket", "user", "id"}
	for prop, want := range map[string]string{
		"order_id": "order", "orderId": "order", "orderID": "order", "ORDER_ID": "order",
		"support_ticket_id": "support_ticket", "supportTicketId": "support_ticket",
		"user_id": "", "order": "", "orders_id": "", "id": "", "paid": "", "valid": "",
	} {
		if got := events.SuggestedModel(prop, keys); got != want {
			t.Errorf("SuggestedModel(%q) = %q, want %q", prop, got, want)
		}
	}
}
