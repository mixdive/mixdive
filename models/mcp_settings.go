package models

// MCPSettingsId is the _id of the MCP settings document in the
// configuration collection.
const MCPSettingsId = "mcp"

// Tool groups an owner or admin exposes to assistants over MCP.
const (
	ToolGroupProject   = "project"
	ToolGroupAnalytics = "analytics"
	ToolGroupPeople    = "people"
	ToolGroupRecords   = "records"
	ToolGroupWeb       = "web"
	ToolGroupMemory    = "memory"
)

// ToolGroups lists every group, in the order the console shows them.
var ToolGroups = []string{ToolGroupProject, ToolGroupAnalytics, ToolGroupPeople, ToolGroupRecords,
	ToolGroupWeb, ToolGroupMemory}

// MCPSettings is how assistants may reach the server over /mcp (Settings →
// MCP access). Every field reads its default when absent: MCP on, every
// group exposed, memory proposals allowed, every member may make tokens.
type MCPSettings struct {
	Id             string   `bson:"_id"` // always MCPSettingsId
	Disabled       bool     `bson:"disabled,omitempty"`
	DisabledGroups []string `bson:"disabled_groups,omitempty"`
	// ProposalsOff stops assistants proposing timeline and knowledge
	// entries; reading stays possible.
	ProposalsOff bool `bson:"proposals_off,omitempty"`
	// TokensAdminsOnly lets only owners and admins make tokens.
	TokensAdminsOnly bool `bson:"tokens_admins_only,omitempty"`
}

// GroupEnabled reports whether a tool group is exposed.
func (m *MCPSettings) GroupEnabled(group string) bool {
	if m == nil {
		return true
	}
	for _, g := range m.DisabledGroups {
		if g == group {
			return false
		}
	}
	return true
}
