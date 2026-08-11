package agent

import "path/filepath"

// claudeCode: global skills ~/.claude/skills/, config dir ~/.claude/.
// Mechanism: copy (spec §10.2; whole-dir symlinks unreliable for Claude Code).
var claudeCode = &Agent{
	ID:          ClaudeCode,
	DisplayName: "Claude Code",
	SkillsDir:   func(home string) string { return filepath.Join(home, ".claude", "skills") },
	Mechanism:   MechanismCopy,
	Binary:      "claude",
	ConfigDir:   func(home string) string { return filepath.Join(home, ".claude") },
}
