package feedback

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// maxVoters is how many voters one request's page lists.
const maxVoters = 200

// EntryGet answers one request: what the author wrote, where it stands,
// and who voted for it — the newest first — each with what Mixdive knows
// about them, and how many of the voters were seen in the product lately.
func EntryGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		d := handlers.Data(c, s)
		var e Entry
		err := d.C(colEntries).FindOne(ctx, bson.M{"_id": c.Param("id")}).Decode(&e)
		if err == mongo.ErrNoDocuments {
			handlers.NotFound(c)
			return
		}
		fail := func() { c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"}) }
		if err != nil {
			fail()
			return
		}
		cur, err := d.C(colVotes).Find(ctx, bson.M{"entry_id": e.Id}, options.Find().
			SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: 1}}).SetLimit(maxVoters))
		if err != nil {
			fail()
			return
		}
		var votes []Vote
		if err := cur.All(ctx, &votes); err != nil {
			fail()
			return
		}
		ids := make([]string, 0, len(votes)+1)
		for _, v := range votes {
			ids = append(ids, v.UserId)
		}
		if e.AuthorId != "" {
			ids = append(ids, e.AuthorId)
		}
		people := peopleJSON(c, s, ids)
		portal := ""
		if st, err := loadSettings(ctx, s, handlers.ProjectScope(c)); err == nil && st.On {
			if cfg, err := s.GetConfiguration(ctx); err == nil {
				portal = st.address(cfg.ServerUrl)
			}
		}
		c.JSON(http.StatusOK, entryDetailJSON(e, votes, people, portal, time.Now().UTC()))
	}
}

// entryDetailJSON is one request's page, shared with the demo. portal is
// the open portal's address, "" while it is closed.
func entryDetailJSON(e Entry, votes []Vote, people map[string]personJSON, portal string, now time.Time) gin.H {
	row := entryJSON(e, people)
	row["body"] = e.Body
	row["portal_url"] = portal
	row["imported"] = e.Imported
	voters := make([]gin.H, 0, len(votes))
	active, profiles := 0, 0
	for _, v := range votes {
		p := people[v.UserId]
		if p.Id == "" {
			p = personJSON{Id: v.UserId, Name: v.UserId}
		}
		if p.Profile {
			profiles++
			if p.active(now) {
				active++
			}
		}
		voters = append(voters, gin.H{"person": p, "voted_at": v.CreatedAt})
	}
	row["voters"] = voters
	row["voters_shown"] = len(voters)
	row["active_voters"] = active
	row["voters_with_profile"] = profiles
	row["active_days"] = activeDays
	row["statuses"] = Statuses
	row["types"] = Types
	return row
}
