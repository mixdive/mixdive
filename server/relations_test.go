// The relation screens through the real router and the real worker: likes
// relating a liker and an author to posts, orders referencing the products
// in them, and a card record linking its account. Mongo-backed (see
// helpers_test.go).
package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mixdive/mixdive/models"
)

// getJSON reads one console API response as a generic object.
func getJSON(t *testing.T, r http.Handler, path string, cookie *http.Cookie) map[string]any {
	t.Helper()
	rec := call(r, http.MethodGet, path, cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// rowsBy indexes a list of objects by the given fields joined with "|".
func rowsBy(t *testing.T, list any, fields ...string) map[string]map[string]any {
	t.Helper()
	items, ok := list.([]any)
	if !ok {
		t.Fatalf("not a list: %v", list)
	}
	out := map[string]map[string]any{}
	for _, it := range items {
		m := it.(map[string]any)
		key := ""
		for i, f := range fields {
			if i > 0 {
				key += "|"
			}
			key += m[f].(string)
		}
		out[key] = m
	}
	return out
}

func TestRelatedRecordsScreens(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	admin := signIn(t, s, models.RoleAdmin)
	const ua = "Go-http-client/1.1"

	// Two likes on p1 (the author named as owner on the record and on each
	// like), one on p2; two orders sharing product sku1, the first for 3
	// items; a card record linking its account; one anonymous like on p1.
	ingestAs(t, r, "/ingest/track", "mx_server_test", ua, "", `{"items":[
		{"event":"post_liked","id":"l1","users":[{"id":"u9"},{"id":"u_author","role":"owner"}],"models":[{"model":"post","id":"p1"}]},
		{"model":"post","id":"p1","data":{"title":"Hello"},"users":[{"id":"u_author","role":"owner"}]}]}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", ua, "",
		`{"event":"post_liked","id":"l2","users":[{"id":"u10"},{"id":"u_author","role":"owner"}],"models":[{"model":"post","id":"p1"}]}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", ua, "",
		`{"event":"post_liked","id":"l3","user_id":"u9","models":[{"model":"post","id":"p2"}]}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", ua, "",
		`{"event":"post_liked","id":"l4","models":[{"model":"post","id":"p1"}]}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", ua, "",
		`{"event":"order_completed","id":"oc1","user_id":"u9","count":3,
		  "models":[{"model":"order","id":"o1"},{"model":"product","id":"sku1"},{"model":"product","id":"sku2"}]}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", ua, "",
		`{"event":"order_completed","id":"oc2","user_id":"u10",
		  "models":[{"model":"order","id":"o2"},{"model":"product","id":"sku1"}]}`)
	ingestAs(t, r, "/ingest/entity", "mx_server_test", ua, "",
		`{"model":"product","id":"sku1","data":{"name":"Wireless mouse"}}`)
	ingestAs(t, r, "/ingest/entity", "mx_server_test", ua, "",
		`{"model":"card","id":"c1","models":[{"model":"account","id":"a1"}]}`)
	// The order's own record also links the product it shares an event
	// with: one row must carry both relations.
	ingestAs(t, r, "/ingest/entity", "mx_server_test", ua, "",
		`{"model":"order","id":"o1","models":[{"model":"product","id":"sku1"}]}`)
	drain(t, s)

	// Record screen: an order lists the products in it, weighted by the
	// order's count; a product lists both orders and the product it shared
	// one with.
	o1 := getJSON(t, r, "/api/models/order/entities/o1", admin)
	rel := rowsBy(t, o1["related"], "model", "id")
	if len(rel) != 2 || rel["product|sku1"]["events"] != float64(3) || rel["product|sku2"]["events"] != float64(3) {
		t.Errorf("order o1 related = %v, want sku1 and sku2 with 3 shared events each", o1["related"])
	}
	if rel["product|sku1"]["links_to"] != true || o1["related"].([]any)[0].(map[string]any)["id"] != "sku1" {
		t.Errorf("order o1 → sku1 = %v, want the link and the shared events on one row, ranked first", rel["product|sku1"])
	}
	if rel["product|sku1"]["label"] != "Wireless mouse" || rel["product|sku1"]["model_name"] != "product" {
		t.Errorf("order o1 → sku1 row = %v, want the product's name as label", rel["product|sku1"])
	}
	if o1["related_total"] != float64(2) {
		t.Errorf("order o1 related_total = %v, want 2", o1["related_total"])
	}
	sku1 := getJSON(t, r, "/api/models/product/entities/sku1", admin)
	rel = rowsBy(t, sku1["related"], "model", "id")
	if len(rel) != 3 || rel["order|o1"]["events"] != float64(3) || rel["order|o2"]["events"] != float64(1) ||
		rel["product|sku2"]["events"] != float64(3) || rel["order|o1"]["linked_from"] != true {
		t.Errorf("product sku1 related = %v, want o1 (3), o2 (1) and sku2 (3)", sku1["related"])
	}
	byModel := rowsBy(t, sku1["related_models"], "model")
	if byModel["order"]["records"] != float64(2) || byModel["product"]["records"] != float64(1) {
		t.Errorf("product sku1 related_models = %v, want order 2, product 1", sku1["related_models"])
	}

	// Record screen, links both ways: the card links to its account first,
	// and the account lists the card as linking to it.
	c1 := getJSON(t, r, "/api/models/card/entities/c1", admin)
	if rows := c1["related"].([]any); len(rows) != 1 || rows[0].(map[string]any)["links_to"] != true ||
		rows[0].(map[string]any)["id"] != "a1" {
		t.Errorf("card c1 related = %v, want account a1 as links_to", c1["related"])
	}
	a1 := getJSON(t, r, "/api/models/account/entities/a1", admin)
	if rows := a1["related"].([]any); len(rows) != 1 || rows[0].(map[string]any)["linked_from"] != true ||
		rows[0].(map[string]any)["id"] != "c1" {
		t.Errorf("account a1 related = %v, want card c1 as linked_from", a1["related"])
	}

	// User page: the liker sees what they liked and bought; the author sees
	// the post they own once, named on it and counted from both likes.
	u9 := getJSON(t, r, "/api/users/u9", admin)
	recs := rowsBy(t, u9["records"], "model", "id", "role")
	for key, want := range map[string]float64{
		"post|p1|actor": 1, "post|p2|actor": 1, "order|o1|actor": 3, "product|sku1|actor": 3, "product|sku2|actor": 3,
	} {
		if recs[key] == nil || recs[key]["events"] != want {
			t.Errorf("u9 record %s = %v, want %v events", key, recs[key], want)
		}
	}
	if u9["records_total"] != float64(5) {
		t.Errorf("u9 records_total = %v, want 5", u9["records_total"])
	}
	author := getJSON(t, r, "/api/users/u_author", admin)
	recs = rowsBy(t, author["records"], "model", "id", "role")
	if p1 := recs["post|p1|owner"]; len(recs) != 1 || p1["events"] != float64(2) || p1["named"] != true || p1["label"] != "Hello" {
		t.Errorf("u_author records = %v, want post p1 as owner, named, 2 events", author["records"])
	}

	// Event report: likes rank the posts, the anonymous like included; the
	// order model, one order per occurrence, gets no card on order_completed.
	likes := getJSON(t, r, "/api/events/post_liked/report?days=7", admin)
	cards := likes["top_records"].([]any)
	if len(cards) != 1 {
		t.Fatalf("post_liked top_records = %v, want one card", cards)
	}
	card := cards[0].(map[string]any)
	top := card["top"].([]any)
	if card["model"] != "post" || len(top) != 2 || top[0].(map[string]any)["id"] != "p1" ||
		top[0].(map[string]any)["events"] != float64(3) || top[0].(map[string]any)["label"] != "Hello" {
		t.Errorf("post_liked top posts = %v, want p1 (3, Hello) then p2", card)
	}
	orders := getJSON(t, r, "/api/events/order_completed/report?days=7", admin)
	cards = orders["top_records"].([]any)
	if len(cards) != 1 || cards[0].(map[string]any)["model"] != "product" {
		t.Errorf("order_completed top_records = %v, want only the product card", cards)
	}
}
