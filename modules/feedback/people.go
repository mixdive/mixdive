package feedback

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// Vote is one person wanting one request. Its id is built from both, so a
// second vote by the same person is a duplicate key and never counts.
type Vote struct {
	Id        string    `bson:"_id"` // sc.Id(voteKey(entry, user))
	ProjectId string    `bson:"project_id"`
	EntryId   string    `bson:"entry_id"`
	UserId    string    `bson:"user_id"`
	CreatedAt time.Time `bson:"created_at"`
}

// voteKey is the unscoped id of a person's vote on a request.
func voteKey(entryId, userId string) string { return entryId + "|" + userId }

// Person is someone who signed in to the portal: the user id, name and
// photo the company's sign-in gave, refreshed on every sign-in.
type Person struct {
	Id        string    `bson:"_id"` // sc.Id(UserId)
	ProjectId string    `bson:"project_id"`
	UserId    string    `bson:"user_id"`
	Name      string    `bson:"name,omitempty"`
	Photo     string    `bson:"photo,omitempty"`
	FirstSeen time.Time `bson:"first_seen"`
	LastSeen  time.Time `bson:"last_seen"`
}

// personJSON is a person as the console shows them: the name and photo
// the portal knows, completed by the user analytics profile with the same
// id when there is one (profile true, with when they were first and last
// seen in the product — the console then links to their user page).
type personJSON struct {
	Id        string     `json:"id"`
	Name      string     `json:"name"`
	Photo     string     `json:"photo"`
	Profile   bool       `json:"profile"`
	FirstSeen *time.Time `json:"first_seen,omitempty"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`
}

// activeDays is how recently a person must have been seen in the product
// to count as active on the console's screens.
const activeDays = 30

// active reports whether the person was seen in the product within
// activeDays of now.
func (p personJSON) active(now time.Time) bool {
	return p.LastSeen != nil && now.Sub(*p.LastSeen) <= activeDays*24*time.Hour
}

// peopleJSON resolves user ids to people for a console response: the
// portal's profiles, and — when user analytics is on in the project — the
// analytics profiles with the same ids. Ids nobody knows still get a row,
// named by their id.
func peopleJSON(c *gin.Context, s *store.Store, ids []string) map[string]personJSON {
	out := make(map[string]personJSON, len(ids))
	if len(ids) == 0 {
		return out
	}
	ctx := c.Request.Context()
	sc := handlers.ProjectScope(c)
	d := s.Data(sc)
	for _, id := range ids {
		out[id] = personJSON{Id: id, Name: id}
	}
	if cur, err := d.C(colPeople).Find(ctx, bson.M{"_id": bson.M{"$in": sc.Ids(ids)}}); err == nil {
		var ps []Person
		if cur.All(ctx, &ps) == nil {
			for _, p := range ps {
				row := out[p.UserId]
				if p.Name != "" {
					row.Name = p.Name
				}
				row.Photo = models.PictureURL(p.Photo)
				out[p.UserId] = row
			}
		}
	}
	if p := handlers.CurrentProject(c); p != nil && !p.ModuleEnabled(module.KeyUsers) {
		return out
	}
	cur, err := d.C(store.ColUsers).Find(ctx,
		bson.M{"_id": bson.M{"$in": sc.Ids(ids)}, "deleting": bson.M{"$ne": true}},
		options.Find().SetProjection(bson.M{"user_id": 1, "name": 1, "username": 1, "picture": 1, "first_seen": 1, "last_seen": 1}))
	if err != nil {
		return out
	}
	var us []models.User
	if cur.All(ctx, &us) != nil {
		return out
	}
	for _, u := range us {
		row, ok := out[u.UserId]
		if !ok {
			continue
		}
		row.Profile = true
		if row.Name == u.UserId {
			if u.Name != "" {
				row.Name = u.Name
			} else if u.Username != "" {
				row.Name = u.Username
			}
		}
		if row.Photo == "" {
			row.Photo = models.PictureURL(u.Picture)
		}
		if !u.FirstSeen.IsZero() {
			fs := u.FirstSeen
			row.FirstSeen = &fs
		}
		if !u.LastSeen.IsZero() {
			ls := u.LastSeen
			row.LastSeen = &ls
		}
		out[u.UserId] = row
	}
	return out
}

// upsertPerson records a sign-in: the name and photo the token carried
// replace the stored ones when it carried them.
func upsertPerson(ctx context.Context, d *store.ProjectData, sc store.Scope, p signIn, now time.Time) error {
	set := bson.M{"user_id": p.UserId, "last_seen": now}
	if p.Name != "" {
		set["name"] = p.Name
	}
	if photo := models.PictureURL(p.Photo); photo != "" {
		set["photo"] = photo
	}
	_, err := d.C(colPeople).UpdateByID(ctx, sc.Id(p.UserId),
		bson.M{"$set": set, "$setOnInsert": bson.M{"first_seen": now}},
		options.Update().SetUpsert(true))
	return err
}
