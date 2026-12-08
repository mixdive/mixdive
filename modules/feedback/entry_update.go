package feedback

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

type entryUpdateRequest struct {
	Status *string `json:"status"`
	Type   *string `json:"type"`
}

// EntryUpdate marks where a request stands, or what kind it is — any
// member of the organization. The title and the details are the author's
// and are not changed here.
func EntryUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req entryUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil || (req.Status == nil && req.Type == nil) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "status or type is required"})
			return
		}
		now := time.Now().UTC()
		set := bson.M{"updated_at": now}
		if req.Status != nil {
			if _, ok := find(Statuses, *req.Status); !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": "unknown status"})
				return
			}
			set["status"] = *req.Status
			set["status_at"] = now
		}
		if req.Type != nil {
			if _, ok := find(Types, *req.Type); !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": "unknown type"})
				return
			}
			set["type"] = *req.Type
		}
		ctx := c.Request.Context()
		d := handlers.Data(c, s)
		var e Entry
		err := d.C(colEntries).FindOneAndUpdate(ctx, bson.M{"_id": c.Param("id")}, bson.M{"$set": set},
			returnAfter()).Decode(&e)
		if err == mongo.ErrNoDocuments {
			handlers.NotFound(c)
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		ids := []string{}
		if e.AuthorId != "" {
			ids = append(ids, e.AuthorId)
		}
		c.JSON(http.StatusOK, entryJSON(e, peopleJSON(c, s, ids)))
	}
}
