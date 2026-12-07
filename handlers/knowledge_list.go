package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// KnowledgeList answers the Knowledge screen: the confirmed entries
// (retired ones too, marked), the proposals waiting for a member, and how
// many of each kind there are. Any member of the project.
func KnowledgeList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		cur, err := Data(c, s).C(store.ColKnowledge).Find(ctx,
			bson.M{"status": bson.M{"$in": bson.A{models.EntryConfirmed, models.EntryProposed}}},
			options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "_id", Value: 1}}).SetLimit(500))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var all []models.KnowledgeEntry
		if err := cur.All(ctx, &all); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, KnowledgeListJSON(all, time.Now().UTC()))
	}
}

// KnowledgeListJSON splits entries into confirmed ones and proposals,
// shared with the demo.
func KnowledgeListJSON(all []models.KnowledgeEntry, now time.Time) gin.H {
	entries, proposals := []gin.H{}, []gin.H{}
	counts := gin.H{}
	for _, k := range models.KnowledgeKinds {
		counts[k] = 0
	}
	for i := range all {
		e := &all[i]
		if e.Status == models.EntryProposed {
			proposals = append(proposals, KnowledgeEntryJSON(e, now))
			continue
		}
		entries = append(entries, KnowledgeEntryJSON(e, now))
		if !e.Retired(now) {
			counts[e.Kind] = counts[e.Kind].(int) + 1
		}
	}
	return gin.H{"entries": entries, "proposals": proposals, "counts": counts}
}

// KnowledgeEntryJSON is one entry as the console shows it.
func KnowledgeEntryJSON(e *models.KnowledgeEntry, now time.Time) gin.H {
	var until any
	if e.ValidUntil != nil {
		until = e.ValidUntil.UTC().Format("2006-01-02")
	}
	return gin.H{
		"id": e.Id, "kind": e.Kind, "title": e.Title, "body": e.Body, "status": e.Status,
		"source": e.Source, "valid_until": until, "retired": e.Retired(now),
		"question_id": e.QuestionId, "author_name": e.AuthorName,
		"confirmed_by_name": e.ConfirmedByName, "confirmed_at": e.ConfirmedAt,
		"created_at": e.CreatedAt, "updated_at": e.UpdatedAt,
	}
}
