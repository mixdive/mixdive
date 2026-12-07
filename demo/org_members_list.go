package demo

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
)

// OrgMembersList serves Settings → Members: the sample's members, owners
// first, then admins, then members, by name within a role, as production
// lists them.
func OrgMembersList(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		ds := src.Dataset()
		members := make([]*Account, 0, len(ds.Accounts))
		for i := range ds.Accounts {
			members = append(members, &ds.Accounts[i])
		}
		rank := map[models.Role]int{models.RoleOwner: 0, models.RoleAdmin: 1, models.RoleMember: 2}
		sort.SliceStable(members, func(i, j int) bool {
			if rank[members[i].Role] != rank[members[j].Role] {
				return rank[members[i].Role] < rank[members[j].Role]
			}
			return members[i].Name < members[j].Name
		})
		me := currentMember(c).Id
		out := make([]gin.H, 0, len(members))
		for _, a := range members {
			out = append(out, gin.H{
				"account_id": a.Id, "name": a.Name, "email": a.Email, "active": a.Active,
				"role": a.Role, "you": a.Id == me, "since": a.CreatedAt,
			})
		}
		c.JSON(http.StatusOK, gin.H{"members": out, "role": currentRole(c)})
	}
}
