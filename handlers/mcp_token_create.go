package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// MaxTokensPerAccount caps how many tokens one account holds in a project.
const MaxTokensPerAccount = 20

// McpTokenCreate makes a personal token for /mcp: it acts as the signed-in
// account, in this project. The token is answered once; only its hash is
// kept. Any member, unless an owner or admin limited tokens to themselves.
func McpTokenCreate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Name string `json:"name"`
		}
		_ = c.ShouldBindJSON(&req)
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = "AI assistant"
		}
		if utf8.RuneCountInString(name) > 60 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "the name is at most 60 characters"})
			return
		}
		ctx := c.Request.Context()
		m, err := s.GetMCPSettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if !mayCreateToken(c, m) {
			c.JSON(http.StatusForbidden, gin.H{"error": "tokens are turned off here, or only owners and admins make them"})
			return
		}
		acct, p := CurrentUser(c), CurrentProject(c)
		n, err := s.Platform(store.ColAccessTokens).CountDocuments(ctx, bson.M{"account_id": acct.Id, "project_id": p.Id})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if n >= MaxTokensPerAccount {
			c.JSON(http.StatusConflict, gin.H{"error": "you hold 20 tokens in this project; revoke one first"})
			return
		}
		token := models.AccessTokenPrefix + NewToken(20)
		t := models.AccessToken{
			Id: models.NewId(), Hash: HashToken(token), Hint: token[len(token)-4:], Name: name,
			AccountId: acct.Id, ProjectId: p.Id, CreatedAt: time.Now().UTC(),
		}
		if _, err := s.Platform(store.ColAccessTokens).InsertOne(ctx, t); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"id": t.Id, "name": t.Name, "hint": t.Hint, "token": token, "created_at": t.CreatedAt})
	}
}

// HashToken is how a personal token is stored and looked up.
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
