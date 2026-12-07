package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// ServerMcpGet answers Settings → MCP access: whether assistants may reach
// /mcp, which tool groups they get, whether they may propose memory, who
// makes tokens, and every token on the server with whose it is. The
// organization's owners and admins.
func ServerMcpGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		m, err := s.GetMCPSettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		out, err := mcpSettingsJSON(ctx, s, m, CurrentUser(c).Id)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, out)
	}
}

func mcpSettingsJSON(ctx context.Context, s *store.Store, m *models.MCPSettings, accountId string) (gin.H, error) {
	managed, err := managedProjectIds(ctx, s, accountId)
	if err != nil {
		return nil, err
	}
	cur, err := s.Platform(store.ColAccessTokens).Find(ctx, bson.M{"project_id": bson.M{"$in": managed}},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(500))
	if err != nil {
		return nil, err
	}
	var list []models.AccessToken
	if err := cur.All(ctx, &list); err != nil {
		return nil, err
	}
	names := map[string]string{}
	var accounts, projects []string
	for _, t := range list {
		accounts, projects = append(accounts, t.AccountId), append(projects, t.ProjectId)
	}
	for col, ids := range map[string][]string{store.ColAccounts: accounts, store.ColProjects: projects} {
		if len(ids) == 0 {
			continue
		}
		rc, err := s.Platform(col).Find(ctx, bson.M{"_id": bson.M{"$in": ids}}, options.Find().SetProjection(bson.M{"name": 1}))
		if err != nil {
			return nil, err
		}
		var rows []struct {
			Id   string `bson:"_id"`
			Name string `bson:"name"`
		}
		if err := rc.All(ctx, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			names[r.Id] = r.Name
		}
	}
	cfg, err := s.GetConfiguration(ctx)
	if err != nil {
		return nil, err
	}
	return gin.H{
		"enabled": !m.Disabled, "groups": enabledGroups(m), "all_groups": models.ToolGroups,
		"proposals": !m.ProposalsOff, "tokens_admins_only": m.TokensAdminsOnly,
		"url": McpURL(cfg.ServerUrl), "tokens": AccessTokensJSON(list, names),
	}, nil
}

// managedProjectIds lists the projects of every organization the account
// owns or administers: the tokens Settings → MCP access shows and may
// revoke. A server holds one organization, but a database may hold more,
// and no organization's admin sees another's tokens.
func managedProjectIds(ctx context.Context, s *store.Store, accountId string) ([]string, error) {
	cur, err := s.Platform(store.ColMemberships).Find(ctx, bson.M{
		"account_id": accountId, "role": bson.M{"$in": []models.Role{models.RoleOwner, models.RoleAdmin}},
	})
	if err != nil {
		return nil, err
	}
	var ms []models.Membership
	if err := cur.All(ctx, &ms); err != nil {
		return nil, err
	}
	orgs := []string{}
	for _, m := range ms {
		orgs = append(orgs, m.OrgId)
	}
	pc, err := s.Platform(store.ColProjects).Find(ctx, bson.M{"org_id": bson.M{"$in": orgs}},
		options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	var ps []struct {
		Id string `bson:"_id"`
	}
	if err := pc.All(ctx, &ps); err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Id)
	}
	return out, nil
}
