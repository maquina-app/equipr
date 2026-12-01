package agent

import "path/filepath"

// claudeCode: global skills ~/.claude/skills/, config dir ~/.claude/;
// project skills <root>/.claude/skills/, project MCP <root>/.mcp.json.
// Mechanism: copy (spec §10.2; whole-dir symlinks unreliable for Claude Code).
var claudeCode = &Agent{
	ID:          ClaudeCode,
	DisplayName: "Claude Code",
	SkillsDir:   func(home string) string { return filepath.Join(home, ".claude", "skills") },
	// Project layout, per Claude Code's docs: project skills live in
	// <root>/.claude/skills/<name>/SKILL.md and project MCP servers in
	// <root>/.mcp.json under "mcpServers".
	ProjectSkillsDir: func(root string) string { return filepath.Join(root, ".claude", "skills") },
	ProjectMCPPath:   func(root string) string { return filepath.Join(root, ".mcp.json") },
	Mechanism:        MechanismCopy,
	Binary:           "claude",
	ConfigDir:        func(home string) string { return filepath.Join(home, ".claude") },
}
