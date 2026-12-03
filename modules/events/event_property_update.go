package events

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// propertyUpdateRequest carries the managed settings; pointers so a PATCH
// only touches what it names.
type propertyUpdateRequest struct {
	Report *bool `json:"report"`
	// RefModel links the property to a data model; "" removes the
	// link.
	RefModel *string `json:"ref_model"`
}

// EventPropertyUpdate sets one collected event property's settings
// (admin): its report flag — a value-breakdown card on the event's report —
// and its link to a data model. Keys are never
// created here — they exist because an occurrence carried them.
func EventPropertyUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req propertyUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if req.Report == nil && req.RefModel == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update"})
			return
		}
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		set, unset := bson.M{}, bson.M{}
		if req.Report != nil {
			set["report"] = *req.Report
		}
		if req.RefModel != nil {
			model := strings.TrimSpace(*req.RefModel)
			switch {
			case model == "":
				unset["ref_model"] = ""
			case model == models.UserModelKey:
				// Users relate through user_id/users with a role; a link
				// has no role to give them.
				c.JSON(http.StatusBadRequest, gin.H{"error": "a property cannot link to users — relate users with user_id or users"})
				return
			default:
				// Only a model that exists: a link to a typo would
				// materialize a model nobody can remove.
				n, err := handlers.Data(c, s).C(store.ColModels).CountDocuments(ctx, bson.M{"_id": sc.Id(model)})
				if err != nil {
					c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
					return
				}
				if n == 0 {
					c.JSON(http.StatusBadRequest, gin.H{"error": "unknown data model: " + model})
					return
				}
				set["ref_model"] = model
			}
		}
		update := bson.M{}
		if len(set) > 0 {
			update["$set"] = set
		}
		if len(unset) > 0 {
			update["$unset"] = unset
		}
		res, err := handlers.Data(c, s).C(store.ColProperties).UpdateByID(ctx,
			sc.Id(PropertyId(PropertyKindEvent, c.Param("key"), c.Param("prop"))), update)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.MatchedCount == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "property not found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}
