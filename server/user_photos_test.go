// Profile photos and usernames on every screen that lists users, through
// the real router and the real worker: both profile write paths keep only
// an http(s) photo, every read hands out only an http(s) photo (even one
// stored before the rule), and two people may share a username.
// Mongo-backed (see helpers_test.go).
package server

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

func TestUserPhotosOnUserLists(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	admin := signIn(t, s, models.RoleAdmin)
	const ua = "Go-http-client/1.1"
	const photo = "https://cdn.example.com/ada.jpg?s=96"

	// u1 and u2 share the username "ada"; only u1's photo is an address.
	// u3's photo arrives through a user record, as a data: URL.
	ingestAs(t, r, "/ingest/user", "mx_server_test", ua, "",
		`{"user_id":"u1","name":"Ada Lovelace","username":"ada","picture":"  `+photo+`  "}`)
	ingestAs(t, r, "/ingest/user", "mx_server_test", ua, "",
		`{"user_id":"u2","username":"ada","picture":"javascript:alert(1)"}`)
	ingestAs(t, r, "/ingest/entity", "mx_server_test", ua, "",
		`{"model":"user","id":"u3","data":{"username":"grace","picture":"data:image/png;base64,AAAA"}}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", ua, "",
		`{"event":"post_liked","id":"l1","user_id":"u1","models":[{"model":"post","id":"p1"}]}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", ua, "",
		`{"event":"post_liked","id":"l2","user_id":"u2","models":[{"model":"post","id":"p1"}]}`)
	drain(t, s)

	ctx := context.Background()
	users := s.Database().Collection(store.ColUsers)
	for _, id := range []string{"u2", "u3"} {
		var u models.User
		if err := users.FindOne(ctx, bson.M{"_id": tsc.Id(id)}).Decode(&u); err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		if u.Picture != "" {
			t.Errorf("%s stored picture %q, want an unusable photo ignored", id, u.Picture)
		}
		if _, ok := u.Custom["picture"]; ok {
			t.Errorf("%s moved the photo into custom data: %v", id, u.Custom)
		}
	}
	// A value stored before the rule existed is never handed out either.
	if _, err := users.UpdateOne(ctx, bson.M{"_id": tsc.Id("u3")}, bson.M{"$set": bson.M{"picture": "javascript:alert(2)"}}); err != nil {
		t.Fatal(err)
	}

	list := rowsBy(t, getJSON(t, r, "/api/users", admin)["users"], "id")
	if list["u1"]["picture"] != photo || list["u2"]["picture"] != "" || list["u3"]["picture"] != "" {
		t.Errorf("users list photos = %v / %v / %v, want the trimmed address for u1 only",
			list["u1"]["picture"], list["u2"]["picture"], list["u3"]["picture"])
	}
	if list["u1"]["username"] != "ada" || list["u2"]["username"] != "ada" {
		t.Errorf("a shared username must list both people: %v, %v", list["u1"], list["u2"])
	}
	if p := getJSON(t, r, "/api/users/u1", admin)["user"].(map[string]any)["picture"]; p != photo {
		t.Errorf("user page photo = %v, want %s", p, photo)
	}
	if p := getJSON(t, r, "/api/users/u3", admin)["user"].(map[string]any)["picture"]; p != "" {
		t.Errorf("user page photo for a stored javascript: URL = %v, want empty", p)
	}

	top := rowsBy(t, getJSON(t, r, "/api/events/post_liked/report", admin)["top_users"], "user_id")
	if top["u1"]["picture"] != photo || top["u1"]["username"] != "ada" || top["u2"]["picture"] != "" {
		t.Errorf("top users = %v, want u1 with its photo and username", top)
	}
	for _, path := range []string{"/api/events/log", "/api/events/post_liked/log"} {
		rows := rowsBy(t, getJSON(t, r, path, admin)["log"], "user_id")
		if rows["u1"]["user_picture"] != photo || rows["u1"]["user_username"] != "ada" ||
			rows["u1"]["user_name"] != "Ada Lovelace" || rows["u2"]["user_picture"] != "" {
			t.Errorf("%s user cells = %v / %v, want u1's name, username and photo", path, rows["u1"], rows["u2"])
		}
	}
	related := rowsBy(t, getJSON(t, r, "/api/models/post/entities/p1", admin)["users"], "user_id")
	if related["u1"]["picture"] != photo || related["u2"]["username"] != "ada" {
		t.Errorf("record's related users = %v, want u1's photo and u2's username", related)
	}
}
