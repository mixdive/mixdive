package models

import "time"

// AccessTokenPrefix starts every personal access token, so a leaked one is
// recognizable as Mixdive's.
const AccessTokenPrefix = "mxp_"

// AccessToken is a personal token an account made under "Connect AI tools"
// for its assistants (Claude Code, Claude Desktop, Cursor) to reach /mcp.
// It acts as that account, in one project, with the tools the server's
// MCP settings expose. Only its SHA-256 is stored; the token itself is
// shown once. Platform collection access_tokens: it is looked up before
// any project is known.
type AccessToken struct {
	Id         string     `bson:"_id"`
	Hash       string     `bson:"hash"` // lowercase hex SHA-256 of the token
	Hint       string     `bson:"hint"` // its last four characters
	Name       string     `bson:"name"`
	AccountId  string     `bson:"account_id"`
	ProjectId  string     `bson:"project_id"`
	CreatedAt  time.Time  `bson:"created_at"`
	LastUsedAt *time.Time `bson:"last_used_at,omitempty"`
}
