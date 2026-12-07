package tools

// Core returns the tools no feature module owns. They are offered in every
// session, whatever modules are enabled.
func Core() []Tool {
	return []Tool{projectTool(), timelineTool(), knowledgeTool(), proposeEntryTool()}
}
