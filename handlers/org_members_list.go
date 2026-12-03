package handlers

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// OrgMembersList lists an organization's members: owners first, then
// admins, then members, each group by name. Any member may read it.
func OrgMembersList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		cur, err := s.Platform(store.ColMemberships).Find(ctx, bson.M{"org_id": CurrentOrgId(c)})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var ms []models.Membership
		if err := cur.All(ctx, &ms); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		ids := make([]string, 0, len(ms))
		for _, m := range ms {
			ids = append(ids, m.AccountId)
		}
		cur, err = s.Platform(store.ColAccounts).Find(ctx, bson.M{"_id": bson.M{"$in": ids}},
			options.Find().SetProjection(bson.M{"name": 1, "email": 1, "active": 1}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var accounts []models.Account
		if err := cur.All(ctx, &accounts); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		byId := map[string]*models.Account{}
		for i := range accounts {
			byId[accounts[i].Id] = &accounts[i]
		}
		rank := map[models.Role]int{models.RoleOwner: 0, models.RoleAdmin: 1, models.RoleMember: 2}
		sort.SliceStable(ms, func(i, j int) bool {
			if rank[ms[i].Role] != rank[ms[j].Role] {
				return rank[ms[i].Role] < rank[ms[j].Role]
			}
			a, b := byId[ms[i].AccountId], byId[ms[j].AccountId]
			return a != nil && b != nil && a.Name < b.Name
		})
		me := CurrentUser(c).Id
		out := make([]gin.H, 0, len(ms))
		for _, m := range ms {
			a := byId[m.AccountId]
			if a == nil {
				continue
			}
			out = append(out, gin.H{
				"account_id": a.Id, "name": a.Name, "email": a.Email, "active": a.Active,
				"role": m.Role, "you": a.Id == me, "since": m.CreatedAt,
			})
		}
		c.JSON(http.StatusOK, gin.H{"members": out, "role": CurrentRole(c)})
	}
}
