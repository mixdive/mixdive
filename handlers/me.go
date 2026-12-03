package handlers

import (
	"context"
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// Me returns the signed-in account with the organization it belongs to,
// its role there and the organization's projects — what the console needs
// to land somewhere and draw the project switcher. The list holds one
// organization on any server set up by this version. last_project_id is
// where the console lands when the URL names no project. Mounted behind
// RequireSession.
func Me(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		a := CurrentUser(c)
		orgs, err := AccountOrganizations(c.Request.Context(), s, a.Id)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"user":            AccountJSON(a),
			"organizations":   orgs,
			"last_project_id": a.LastProjectId,
		})
	}
}

// AccountOrganizations lists the organizations an account belongs to, with
// its role and each organization's projects, organizations and projects
// in creation order. Projects being deleted are left out.
func AccountOrganizations(ctx context.Context, s *store.Store, accountId string) ([]gin.H, error) {
	cur, err := s.Platform(store.ColMemberships).Find(ctx, bson.M{"account_id": accountId})
	if err != nil {
		return nil, err
	}
	var ms []models.Membership
	if err := cur.All(ctx, &ms); err != nil {
		return nil, err
	}
	out := []gin.H{}
	if len(ms) == 0 {
		return out, nil
	}
	roles := map[string]models.Role{}
	ids := make([]string, 0, len(ms))
	for _, m := range ms {
		roles[m.OrgId] = m.Role
		ids = append(ids, m.OrgId)
	}
	cur, err = s.Platform(store.ColOrganizations).Find(ctx,
		bson.M{"_id": bson.M{"$in": ids}},
		options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var orgs []models.Organization
	if err := cur.All(ctx, &orgs); err != nil {
		return nil, err
	}
	cur, err = s.Platform(store.ColProjects).Find(ctx,
		bson.M{"org_id": bson.M{"$in": ids}, "deleting_at": bson.M{"$exists": false}},
		options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var projects []models.Project
	if err := cur.All(ctx, &projects); err != nil {
		return nil, err
	}
	byOrg := map[string][]gin.H{}
	for i := range projects {
		p := &projects[i]
		byOrg[p.OrgId] = append(byOrg[p.OrgId], gin.H{"id": p.Id, "name": p.Name})
	}
	sort.SliceStable(orgs, func(i, j int) bool { return orgs[i].CreatedAt.Before(orgs[j].CreatedAt) })
	for i := range orgs {
		o := &orgs[i]
		ps := byOrg[o.Id]
		if ps == nil {
			ps = []gin.H{}
		}
		out = append(out, gin.H{"id": o.Id, "name": o.Name, "role": roles[o.Id], "projects": ps})
	}
	return out, nil
}
